package app

import (
	"encoding/json"
	"errors"
	"strings"

	"ares/internal/permissions"
)

// permissionsSettingKey — ключ политики разрешений инструментов в таблице settings.
const permissionsSettingKey = "permissions_policy"

// LoadPermissionsPolicy читает permissions_policy из существующей ares.db (не создавая
// файл БД). Нет файла/ключа → пустая политика (allow all, обратная совместимость).
// Битый JSON/невалидная политика → ошибка (для UI/тестов); permissionManager() при
// ошибке деградирует к пустой политике, чтобы не ломать работу.
func (r *Runtime) LoadPermissionsPolicy() (permissions.Policy, error) {
	if r == nil {
		return permissions.Policy{}, nil
	}
	db, ok, err := openSettingsDBRead(r.SettingsDir)
	if err != nil {
		return permissions.Policy{}, err
	}
	if !ok || db == nil {
		return permissions.Policy{}, nil
	}
	defer func() { _ = db.Close() }()
	raw, ok, err := db.Get(permissionsSettingKey)
	if err != nil {
		return permissions.Policy{}, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return permissions.Policy{}, nil
	}
	var p permissions.Policy
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return permissions.Policy{}, err
	}
	p = p.Normalized()
	if err := p.Validate(); err != nil {
		return permissions.Policy{}, err
	}
	return p, nil
}

// SavePermissionsPolicy нормализует и валидирует политику, пишет её в settings DB и
// живо применяет к общему Manager (новые вызовы инструментов, включая уже идущий ход,
// видят новую политику на следующем preflight). При ошибке валидации/записи живой
// менеджер не меняется.
func (r *Runtime) SavePermissionsPolicy(p permissions.Policy) error {
	if r == nil {
		return errors.New("app: нет рантайма")
	}
	np := p.Normalized()
	if err := np.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(np)
	if err != nil {
		return err
	}
	db, err := openSettingsDBForWrite(r.SettingsDir)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := db.Set(permissionsSettingKey, string(data)); err != nil {
		return err
	}
	r.permissionManager().SetPolicy(np)
	return nil
}

// PermissionManager — экспортированный доступ к общему менеджеру политики разрешений
// (например, для сброса сессионных грантов из меню TUI).
func (r *Runtime) PermissionManager() *permissions.Manager { return r.permissionManager() }

// permissionManager возвращает общий на Runtime потокобезопасный менеджер политики:
// ленивая загрузка из БД один раз (в т.ч. для тестовых &Runtime{}); при ошибке чтения
// или битом JSON — пустая политика (безопасная деградация к прежнему allow-all).
func (r *Runtime) permissionManager() *permissions.Manager {
	if r == nil {
		return nil
	}
	r.permMu.Lock()
	defer r.permMu.Unlock()
	if r.permMgr != nil {
		return r.permMgr
	}
	if !r.permLoaded {
		p, err := r.LoadPermissionsPolicy()
		if err != nil {
			p = permissions.Policy{}
		}
		r.permMgr = permissions.NewManager(p)
		r.permLoaded = true
	}
	return r.permMgr
}
