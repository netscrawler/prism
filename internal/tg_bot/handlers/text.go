package handlers

// TextHandler направляет текстовые сообщения согласно состоянию диалога.
type TextHandler struct {
	// adminhandler обрабатывает текстовые команды администратора.
	adminhandler *AdminHandler
	// userhandler обрабатывает текстовые команды пользователя.
	userhandler *UserHandler
	// state хранит состояние текущих диалогов.
	state *State
}

// NewTextHandler создаёт обработчик текстовых сообщений для администратора и пользователя.
func NewTextHandler(
	adminhandler *AdminHandler,
	userhandler *UserHandler,
	state *State,
) *TextHandler {
	return &TextHandler{
		adminhandler: adminhandler,
		userhandler:  userhandler,
		state:        state,
	}
}
