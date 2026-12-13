package service

import "context"

// ScriptSaver задаёт сохранение Lua-скрипта для [ScriptManager].
type ScriptSaver interface {
	// Save записывает скрипт под заданным именем.
	Save(ctx context.Context, name, script string) error
}

// ScriptManager сохраняет Lua-скрипты в хранилище.
type ScriptManager struct {
	// store сохраняет и загружает данные сервиса.
	store ScriptSaver
}

// NewScriptManager создаёт менеджер Lua-скриптов.
func NewScriptManager(store ScriptSaver) *ScriptManager {
	return &ScriptManager{store: store}
}

// Save сохраняет Lua-скрипт.
func (m *ScriptManager) Save(ctx context.Context, name, script string) error {
	return m.store.Save(ctx, name, script)
}
