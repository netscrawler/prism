package dto

// ChangePasswordRequest содержит текущий и новый пароли для смены.
type ChangePasswordRequest struct {
	// CurrentPassword действующий пароль.
	CurrentPassword string `json:"current_password"`
	// NewPassword новый пароль.
	NewPassword string `json:"new_password"`
}

// ResetPasswordRequest содержит новый пароль для административного сброса.
type ResetPasswordRequest struct {
	// NewPassword новый пароль.
	NewPassword string `json:"new_password"`
}
