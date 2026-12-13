package stdlib

import luaEngine "github.com/yuin/gopher-lua"

// Plug регистрирует функции плагина в Lua-состоянии.
type Plug interface {
	// Register добавляет функции плагина в переданное Lua-состояние.
	Register(l *luaEngine.LState)
}

// STD хранит набор стандартных Lua-плагинов.
type STD struct {
	// plugs содержит зарегистрированные стандартные Lua-плагины.
	plugs []Plug
}

// NewSTD создаёт набор стандартных Lua-плагинов.
func NewSTD(plugs ...Plug) *STD {
	return &STD{
		plugs: plugs,
	}
}

// Register регистрирует функции модуля в Lua-состоянии.
func (s *STD) Register(l *luaEngine.LState) {
	for _, plug := range s.plugs {
		plug.Register(l)
	}
}
