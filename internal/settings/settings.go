// Package settings — хранилище настроек ARES в SQLite-файле (обычно <settingsDir>/ares.db).
package settings

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// openDDLmu сериализует инициализацию схемы в Open внутри процесса: одновременное
// открытие нового ares.db из нескольких горутин иначе ловит SQLITE_BUSY на переходе
// в WAL / CREATE TABLE. Межпроцессные гонки дополнительно закрывает retry в execInitDDL.
var openDDLmu sync.Mutex

// DB — открытая SQLite-база настроек (таблица settings, key→value).
type DB struct {
	db   *sql.DB
	path string
}

// Open открывает (или создаёт) SQLite-файл настроек. Идемпотентно: существующие данные сохраняются.
func Open(path string) (*DB, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("settings: пустой путь к базе")
	}
	if strings.Contains(path, "?") {
		return nil, errors.New(`settings: путь к БД не должен содержать "?"`)
	}
	path = filepath.Clean(path)
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("settings: создать каталог %s: %w", dir, err)
		}
	}
	// Pre-create with 0600 so the SQLite file is not created world-readable (Windows ignores perms).
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		_ = f.Close()
	} else {
		return nil, fmt.Errorf("settings: создать файл %s: %w", path, err)
	}

	openDDLmu.Lock()
	defer openDDLmu.Unlock()
	// modernc splits the DSN at '?' and passes a non-"file:" name to SQLite literally
	// (no percent-decoding), so '%' and '#' stay as-is; '?' is rejected above.
	db, err := sql.Open("sqlite", filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, fmt.Errorf("settings: открыть базу: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := execInitDDL(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &DB{db: db, path: path}, nil
}

// execInitDDL выполняет идемпотентные CREATE TABLE IF NOT EXISTS с повтором на
// межпроцессную гонку SQLITE_BUSY/"database is locked" (до 8 попыток, паузы
// 25/50/…/175 мс, без паузы при успехе); прочие ошибки возвращаются сразу.
// Тексты обёрток сохранены прежними.
func execInitDDL(db *sql.DB) error {
	const settingsDDL = `CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`
	const keysDDL = `CREATE TABLE IF NOT EXISTS provider_keys (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		provider TEXT NOT NULL,
		name TEXT NOT NULL,
		key_enc TEXT NOT NULL,
		hint TEXT NOT NULL DEFAULT '',
		active INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE(provider, name)
	)`
	const maxAttempts = 8
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if _, err := db.Exec(settingsDDL); err != nil {
			if isSQLiteBusy(err) && attempt < maxAttempts-1 {
				time.Sleep(time.Duration(attempt+1) * 25 * time.Millisecond)
				continue
			}
			return fmt.Errorf("settings: создать таблицу settings: %w", err)
		}
		if _, err := db.Exec(keysDDL); err != nil {
			if isSQLiteBusy(err) && attempt < maxAttempts-1 {
				time.Sleep(time.Duration(attempt+1) * 25 * time.Millisecond)
				continue
			}
			return fmt.Errorf("settings: создать таблицу provider_keys: %w", err)
		}
		return nil
	}
	return nil
}

func isSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sqlite_busy") || strings.Contains(msg, "database is locked")
}

// Close закрывает базу.
func (d *DB) Close() error {
	if d == nil || d.db == nil {
		return nil
	}
	return d.db.Close()
}

// Path возвращает путь к SQLite-файлу.
func (d *DB) Path() string { return d.path }

func checkKey(key string) error {
	if key == "" {
		return errors.New("settings: пустой ключ")
	}
	return nil
}

// Get возвращает значение по ключу; ok=false, если ключа нет.
func (d *DB) Get(key string) (string, bool, error) {
	if err := checkKey(key); err != nil {
		return "", false, err
	}
	var v string
	err := d.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("settings: чтение ключа %q: %w", key, err)
	}
	return v, true, nil
}

// Set сохраняет значение по ключу (upsert). Пустое значение допустимо.
func (d *DB) Set(key, value string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	if _, err := d.db.Exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		return fmt.Errorf("settings: запись ключа %q: %w", key, err)
	}
	return nil
}

// SetMany сохраняет все пары в одной транзакции (upsert).
func (d *DB) SetMany(values map[string]string) error {
	for k := range values {
		if err := checkKey(k); err != nil {
			return err
		}
	}
	tx, err := d.db.Begin()
	if err != nil {
		return fmt.Errorf("settings: начать транзакцию: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`)
	if err != nil {
		return fmt.Errorf("settings: подготовить запись: %w", err)
	}
	defer func() { _ = stmt.Close() }()
	for k, v := range values {
		if _, err := stmt.Exec(k, v); err != nil {
			return fmt.Errorf("settings: запись ключа %q: %w", k, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("settings: фиксация транзакции: %w", err)
	}
	return nil
}

// Apply применяет удаления и upsert-обновления одной транзакцией.
// Сначала применяются deletes, затем updates (при совпадении ключа побеждает update).
// Пустой ключ в updates или deletes — ошибка до начала изменений.
func (d *DB) Apply(updates map[string]string, deletes []string) error {
	for _, k := range deletes {
		if err := checkKey(k); err != nil {
			return err
		}
	}
	for k := range updates {
		if err := checkKey(k); err != nil {
			return err
		}
	}
	tx, err := d.db.Begin()
	if err != nil {
		return fmt.Errorf("settings: начать транзакцию: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if len(deletes) > 0 {
		stmt, err := tx.Prepare(`DELETE FROM settings WHERE key = ?`)
		if err != nil {
			return fmt.Errorf("settings: подготовить удаление: %w", err)
		}
		defer func() { _ = stmt.Close() }()
		for _, k := range deletes {
			if _, err := stmt.Exec(k); err != nil {
				return fmt.Errorf("settings: удаление ключа %q: %w", k, err)
			}
		}
	}
	if len(updates) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`)
		if err != nil {
			return fmt.Errorf("settings: подготовить запись: %w", err)
		}
		defer func() { _ = stmt.Close() }()
		for k, v := range updates {
			if _, err := stmt.Exec(k, v); err != nil {
				return fmt.Errorf("settings: запись ключа %q: %w", k, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("settings: фиксация транзакции: %w", err)
	}
	return nil
}

// Delete удаляет ключ (несуществующий ключ — не ошибка).
func (d *DB) Delete(key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	if _, err := d.db.Exec(`DELETE FROM settings WHERE key = ?`, key); err != nil {
		return fmt.Errorf("settings: удаление ключа %q: %w", key, err)
	}
	return nil
}

// All возвращает все пары key→value.
func (d *DB) All() (map[string]string, error) {
	rows, err := d.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, fmt.Errorf("settings: чтение всех настроек: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("settings: чтение строки: %w", err)
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("settings: чтение всех настроек: %w", err)
	}
	return out, nil
}
