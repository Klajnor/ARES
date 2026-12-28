package app

import (
	"ares/internal/config"
	"ares/internal/roles"
)

// RuntimeSettingsSnapshot — согласованный снимок полей Runtime, которые меняют
// PersistSettings/RefreshProviderKeys/self_config apply.
// Config скопирован по значению (PersistSettings присваивает новый config.Config целиком,
// старую структуру никто не мутирует), Env — новая map-копия, Roles — указатель на
// *roles.Config (PersistSettings/RefreshProviderKeys заменяют указатель целиком, старый
// объект после сборки не мутируется).
type RuntimeSettingsSnapshot struct {
	Config    config.Config
	Roles     *roles.Config
	Primary   string
	Workspace string
	Env       map[string]string
}

// SnapshotSettings возвращает снимок настроечных полей Runtime под r.settingsMu.
// Лок удерживается только на копирование полей в памяти и отпускается до возврата:
// вызывающий работает с собственной копией Config и копией map Env.
// При r == nil возвращает пустой снимок без паники.
func (r *Runtime) SnapshotSettings() RuntimeSettingsSnapshot {
	if r == nil {
		return RuntimeSettingsSnapshot{Env: map[string]string{}}
	}
	r.settingsMu.Lock()
	defer r.settingsMu.Unlock()
	return r.snapshotSettingsLocked()
}

// snapshotSettingsLocked — то же под уже взятым r.settingsMu.
func (r *Runtime) snapshotSettingsLocked() RuntimeSettingsSnapshot {
	return RuntimeSettingsSnapshot{
		Config:    r.Config,
		Roles:     r.Roles,
		Primary:   r.Primary,
		Workspace: r.Workspace,
		Env:       r.envCopyLocked(),
	}
}

// envCopyLocked возвращает новую map-копию r.Env (не-nil map, даже если r.Env == nil).
// Вызывается только под r.settingsMu.
func (r *Runtime) envCopyLocked() map[string]string {
	out := make(map[string]string, len(r.Env))
	for k, v := range r.Env {
		out[k] = v
	}
	return out
}

// envCopy возвращает копию r.Env под r.settingsMu (безопасно читать из других горутин).
func (r *Runtime) envCopy() map[string]string {
	if r == nil {
		return map[string]string{}
	}
	r.settingsMu.Lock()
	defer r.settingsMu.Unlock()
	return r.envCopyLocked()
}
