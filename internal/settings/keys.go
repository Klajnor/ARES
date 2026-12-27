package settings

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"ares/internal/i18n"
	"ares/internal/security"
)

// ProviderKey — метаданные именованного API-ключа провайдера (без самого секрета).
type ProviderKey struct {
	ID        int64  `json:"id"`
	Provider  string `json:"provider"`
	Name      string `json:"name"`
	Active    bool   `json:"active"`
	Hint      string `json:"hint"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

const providerKeyColumns = `id, provider, name, active, hint, created_at, updated_at`

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

// keyHint возвращает маску секрета: последние 4 символа для длинных ключей, иначе "…".
func keyHint(secret string) string {
	r := []rune(secret)
	if len(r) > 4 {
		return "…" + string(r[len(r)-4:])
	}
	return "…"
}

func trimKeyFields(provider, name string) (string, string, error) {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return "", "", errors.New("settings: пустой провайдер ключа")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", errors.New("settings: пустое имя ключа")
	}
	return provider, name, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanProviderKey(row rowScanner) (ProviderKey, error) {
	var k ProviderKey
	var active int
	if err := row.Scan(&k.ID, &k.Provider, &k.Name, &active, &k.Hint, &k.CreatedAt, &k.UpdatedAt); err != nil {
		return ProviderKey{}, err
	}
	k.Active = active != 0
	return k, nil
}

type queryRower interface {
	QueryRow(query string, args ...any) *sql.Row
}

func getProviderKey(q queryRower, provider, name string) (ProviderKey, bool, error) {
	row := q.QueryRow(`SELECT `+providerKeyColumns+` FROM provider_keys WHERE provider = ? AND name = ?`, provider, name)
	k, err := scanProviderKey(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ProviderKey{}, false, nil
	}
	if err != nil {
		return ProviderKey{}, false, fmt.Errorf("settings: чтение ключа провайдера %q/%q: %w", provider, name, err)
	}
	return k, true, nil
}

// ListProviderKeys возвращает именованные ключи провайдера (пустой provider — все),
// отсортированные по provider, name. Секреты не расшифровываются.
func (d *DB) ListProviderKeys(provider string) ([]ProviderKey, error) {
	provider = strings.TrimSpace(provider)
	query := `SELECT ` + providerKeyColumns + ` FROM provider_keys`
	var args []any
	if provider != "" {
		query += ` WHERE provider = ?`
		args = append(args, provider)
	}
	query += ` ORDER BY provider, name`
	rows, err := d.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("settings: чтение ключей провайдеров: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []ProviderKey{}
	for rows.Next() {
		k, err := scanProviderKey(rows)
		if err != nil {
			return nil, fmt.Errorf("settings: чтение строки ключа провайдера: %w", err)
		}
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("settings: чтение ключей провайдеров: %w", err)
	}
	return out, nil
}

// AddProviderKey добавляет именованный ключ провайдера. Секрет шифруется перед записью.
// Первый ключ провайдера автоматически становится активным. Дубликат (provider, name) — ошибка.
func (d *DB) AddProviderKey(provider, name, secret string) (ProviderKey, error) {
	provider, name, err := trimKeyFields(provider, name)
	if err != nil {
		return ProviderKey{}, err
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return ProviderKey{}, errors.New("settings: пустой API-ключ")
	}
	keyEnc, err := security.ProtectSecret(secret)
	if err != nil {
		return ProviderKey{}, fmt.Errorf("settings: зашифровать API-ключ: %w", err)
	}
	hint := keyHint(secret)
	now := nowRFC3339()

	tx, err := d.db.Begin()
	if err != nil {
		return ProviderKey{}, fmt.Errorf("settings: начать транзакцию: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM provider_keys WHERE provider = ? AND name = ?`, provider, name).Scan(&exists); err != nil {
		return ProviderKey{}, fmt.Errorf("settings: проверка ключа провайдера: %w", err)
	}
	if exists > 0 {
		return ProviderKey{}, fmt.Errorf("settings: ключ %q для провайдера %q уже существует", name, provider)
	}
	var total int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM provider_keys WHERE provider = ?`, provider).Scan(&total); err != nil {
		return ProviderKey{}, fmt.Errorf("settings: подсчёт ключей провайдера: %w", err)
	}
	active := 0
	if total == 0 {
		active = 1
	}
	res, err := tx.Exec(`INSERT INTO provider_keys(provider, name, key_enc, hint, active, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		provider, name, keyEnc, hint, active, now, now)
	if err != nil {
		return ProviderKey{}, fmt.Errorf("settings: запись ключа провайдера %q/%q: %w", provider, name, err)
	}
	id, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return ProviderKey{}, fmt.Errorf("settings: фиксация транзакции: %w", err)
	}
	return ProviderKey{ID: id, Provider: provider, Name: name, Active: active == 1, Hint: hint, CreatedAt: now, UpdatedAt: now}, nil
}

// UpdateProviderKey заменяет секрет (и маску) существующего ключа, обновляя updated_at.
func (d *DB) UpdateProviderKey(provider, name, secret string) (ProviderKey, error) {
	provider, name, err := trimKeyFields(provider, name)
	if err != nil {
		return ProviderKey{}, err
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return ProviderKey{}, errors.New("settings: пустой API-ключ")
	}
	keyEnc, err := security.ProtectSecret(secret)
	if err != nil {
		return ProviderKey{}, fmt.Errorf("settings: зашифровать API-ключ: %w", err)
	}
	hint := keyHint(secret)
	now := nowRFC3339()

	tx, err := d.db.Begin()
	if err != nil {
		return ProviderKey{}, fmt.Errorf("settings: начать транзакцию: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(`UPDATE provider_keys SET key_enc = ?, hint = ?, updated_at = ? WHERE provider = ? AND name = ?`,
		keyEnc, hint, now, provider, name)
	if err != nil {
		return ProviderKey{}, fmt.Errorf("settings: обновление ключа провайдера %q/%q: %w", provider, name, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ProviderKey{}, fmt.Errorf("settings: ключ %q для провайдера %q не найден", name, provider)
	}
	k, ok, err := getProviderKey(tx, provider, name)
	if err != nil {
		return ProviderKey{}, err
	}
	if !ok {
		return ProviderKey{}, fmt.Errorf("settings: ключ %q для провайдера %q не найден", name, provider)
	}
	if err := tx.Commit(); err != nil {
		return ProviderKey{}, fmt.Errorf("settings: фиксация транзакции: %w", err)
	}
	return k, nil
}

// RenameProviderKey переименовывает ключ провайдера; новое имя должно быть уникальным в провайдере.
func (d *DB) RenameProviderKey(provider, oldName, newName string) (ProviderKey, error) {
	provider, oldName, err := trimKeyFields(provider, oldName)
	if err != nil {
		return ProviderKey{}, err
	}
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return ProviderKey{}, errors.New("settings: пустое имя ключа")
	}

	tx, err := d.db.Begin()
	if err != nil {
		return ProviderKey{}, fmt.Errorf("settings: начать транзакцию: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, ok, err := getProviderKey(tx, provider, oldName); err != nil {
		return ProviderKey{}, err
	} else if !ok {
		return ProviderKey{}, fmt.Errorf("settings: ключ %q для провайдера %q не найден", oldName, provider)
	}
	if newName != oldName {
		if _, ok, err := getProviderKey(tx, provider, newName); err != nil {
			return ProviderKey{}, err
		} else if ok {
			return ProviderKey{}, fmt.Errorf("settings: ключ %q для провайдера %q уже существует", newName, provider)
		}
		now := nowRFC3339()
		if _, err := tx.Exec(`UPDATE provider_keys SET name = ?, updated_at = ? WHERE provider = ? AND name = ?`,
			newName, now, provider, oldName); err != nil {
			return ProviderKey{}, fmt.Errorf("settings: переименование ключа провайдера %q/%q: %w", provider, oldName, err)
		}
	}
	k, ok, err := getProviderKey(tx, provider, newName)
	if err != nil {
		return ProviderKey{}, err
	}
	if !ok {
		return ProviderKey{}, fmt.Errorf("settings: ключ %q для провайдера %q не найден", newName, provider)
	}
	if err := tx.Commit(); err != nil {
		return ProviderKey{}, fmt.Errorf("settings: фиксация транзакции: %w", err)
	}
	return k, nil
}

// SetActiveProviderKey делает ключ активным для провайдера (сбрасывая флаг у остальных).
func (d *DB) SetActiveProviderKey(provider, name string) error {
	provider, name, err := trimKeyFields(provider, name)
	if err != nil {
		return err
	}
	tx, err := d.db.Begin()
	if err != nil {
		return fmt.Errorf("settings: начать транзакцию: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, ok, err := getProviderKey(tx, provider, name); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("settings: ключ %q для провайдера %q не найден", name, provider)
	}
	if _, err := tx.Exec(`UPDATE provider_keys SET active = CASE WHEN name = ? THEN 1 ELSE 0 END WHERE provider = ?`, name, provider); err != nil {
		return fmt.Errorf("settings: смена активного ключа %q/%q: %w", provider, name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("settings: фиксация транзакции: %w", err)
	}
	return nil
}

// DeleteProviderKey удаляет ключ. Если удалённый ключ был активным и остались другие ключи
// провайдера, активным назначается первый по имени.
func (d *DB) DeleteProviderKey(provider, name string) (bool, error) {
	provider, name, err := trimKeyFields(provider, name)
	if err != nil {
		return false, err
	}
	tx, err := d.db.Begin()
	if err != nil {
		return false, fmt.Errorf("settings: начать транзакцию: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	k, ok, err := getProviderKey(tx, provider, name)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	if _, err := tx.Exec(`DELETE FROM provider_keys WHERE provider = ? AND name = ?`, provider, name); err != nil {
		return false, fmt.Errorf("settings: удаление ключа провайдера %q/%q: %w", provider, name, err)
	}
	if k.Active {
		var next string
		err := tx.QueryRow(`SELECT name FROM provider_keys WHERE provider = ? ORDER BY name LIMIT 1`, provider).Scan(&next)
		if err == nil {
			if _, err := tx.Exec(`UPDATE provider_keys SET active = 1 WHERE provider = ? AND name = ?`, provider, next); err != nil {
				return false, fmt.Errorf("settings: назначение активного ключа %q/%q: %w", provider, next, err)
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("settings: выбор следующего ключа %q: %w", provider, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("settings: фиксация транзакции: %w", err)
	}
	return true, nil
}

// DeleteProviderKeys одной транзакцией удаляет все именованные ключи провайдера и
// возвращает число удалённых строк. Пустой provider — ошибка.
func (d *DB) DeleteProviderKeys(provider string) (int, error) {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return 0, errors.New("settings: пустой провайдер ключа")
	}
	tx, err := d.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("settings: начать транзакцию: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`DELETE FROM provider_keys WHERE provider = ?`, provider)
	if err != nil {
		return 0, fmt.Errorf("settings: удаление ключей провайдера %q: %w", provider, err)
	}
	removed, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("settings: удаление ключей провайдера %q: %w", provider, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("settings: фиксация транзакции: %w", err)
	}
	return int(removed), nil
}

// ActiveProviderKey возвращает расшифрованный активный ключ провайдера (если флага нет —
// первый по имени). Секрет расшифровывается на этой машине; ошибка расшифровки не содержит шифртекст.
func (d *DB) ActiveProviderKey(provider string) (secret string, name string, ok bool, err error) {
	return d.ActiveProviderKeyLang(provider, i18n.Lang())
}

// ActiveProviderKeyLang — как ActiveProviderKey, но язык ошибки расшифровки задаётся явно
// (пустой lang → i18n.Lang()).
func (d *DB) ActiveProviderKeyLang(provider, lang string) (secret string, name string, ok bool, err error) {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return "", "", false, errors.New("settings: пустой провайдер ключа")
	}
	var keyEnc string
	err = d.db.QueryRow(`SELECT name, key_enc FROM provider_keys WHERE provider = ? ORDER BY active DESC, name ASC LIMIT 1`, provider).Scan(&name, &keyEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("settings: чтение активного ключа провайдера %q: %w", provider, err)
	}
	secret, err = decryptKeySecret(provider, name, keyEnc, lang)
	if err != nil {
		return "", "", false, err
	}
	return secret, name, true, nil
}

func decryptKeySecret(provider, name, keyEnc, lang string) (string, error) {
	secret, err := security.UnprotectSecret(keyEnc)
	if err != nil {
		if strings.TrimSpace(lang) == "" {
			lang = i18n.Lang()
		}
		msg := i18n.T(lang, "settings.keys.decryptFailed", name, provider)
		return "", fmt.Errorf("%s: %w", msg, err)
	}
	return secret, nil
}

// ProviderKeySecret возвращает расшифрованный секрет именованного ключа провайдера
// (ok=false, если ключа нет). Используется для отката изменений ключа при ошибке.
func (d *DB) ProviderKeySecret(provider, name string) (string, bool, error) {
	provider, name, err := trimKeyFields(provider, name)
	if err != nil {
		return "", false, err
	}
	var keyEnc string
	err = d.db.QueryRow(`SELECT key_enc FROM provider_keys WHERE provider = ? AND name = ?`, provider, name).Scan(&keyEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("settings: чтение ключа провайдера %q/%q: %w", provider, name, err)
	}
	secret, err := decryptKeySecret(provider, name, keyEnc, i18n.Lang())
	if err != nil {
		return "", false, err
	}
	return secret, true, nil
}

// HasProviderKeys сообщает, есть ли именованные ключи у провайдера (пустой provider — любые).
func (d *DB) HasProviderKeys(provider string) (bool, error) {
	provider = strings.TrimSpace(provider)
	query := `SELECT EXISTS(SELECT 1 FROM provider_keys)`
	var args []any
	if provider != "" {
		query = `SELECT EXISTS(SELECT 1 FROM provider_keys WHERE provider = ?)`
		args = append(args, provider)
	}
	var exists int
	if err := d.db.QueryRow(query, args...).Scan(&exists); err != nil {
		return false, fmt.Errorf("settings: проверка ключей провайдера %q: %w", provider, err)
	}
	return exists != 0, nil
}
