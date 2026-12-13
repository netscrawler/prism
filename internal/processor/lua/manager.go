package lua

import (
	"context"
	"fmt"

	"support_bot/internal/processor/lua/stdlib"
)

// PluginProvider загружает исходный код Lua-плагина по имени.
type PluginProvider interface {
	// GetByName возвращает исходный код Lua-плагина по его имени.
	GetByName(ctx context.Context, name string) (string, error)
}

// Manager создаёт отдельные Lua-плагины из текста скрипта или по имени из
// [PluginProvider] и подключает к ним разрешённые стандартные функции.
type Manager struct {
	// config задаёт разрешённые модули для каждого Lua-плагина.
	config *Config

	// provider загружает исходный код Lua-плагина.
	provider PluginProvider

	// plugSTD содержит стандартные Lua-плагины.
	plugSTD *stdlib.STD
}

// NewManager сохраняет конфигурацию, источник скриптов и набор стандартных
// функций для создания изолированных Lua-плагинов.
func NewManager(
	cfg *Config,
	provider PluginProvider,
	std *stdlib.STD,
) *Manager {
	return &Manager{
		config:   cfg,
		provider: provider,
		plugSTD:  std,
	}
}

// NewPlugin создаёт Lua-плагин из исходного кода.
func (m *Manager) NewPlugin(ctx context.Context, plug string) (*Plugin, error) {
	// создаем конфигурацию runtime из AllowedModules
	runtimeCfg := &RuntimeConfig{
		AllowedModules: m.config.AllowedModules,
		CallStackSize:  256,
		RegistrySize:   256,
	}

	// создаем новый экземпляр Lua-плагина
	// при этом загружается и выполняется Lua-скрипт
	plugin, err := NewLuaPlugin(ctx, plug, runtimeCfg, m.plugSTD)
	if err != nil {
		return new(Plugin), fmt.Errorf("failed to create plugin: %w", err)
	}

	return plugin, nil
}

// NewPluginFromName загружает исходный код по имени и создаёт Lua-плагин.
func (m *Manager) NewPluginFromName(
	ctx context.Context,
	name string,
) (*Plugin, error) {
	plugStr, err := m.provider.GetByName(ctx, name)
	if err != nil {
		return nil, err
	}

	return m.NewPlugin(ctx, plugStr)
}
