package auth

// visible — объект с ограниченной видимостью: сам решает, виден ли он
// данной учётке. Правила — в самом ресурсе (например, отчёты), не здесь.
type visible interface {
	// VisibleTo проверяет, доступна ли запись пользователю.
	VisibleTo(p Principal) bool
}

// Visible отвечает, виден ли объект учётке p. Объект без ограниченной
// видимости (не реализует visible) виден всем.
func Visible(p Principal, obj any) bool {
	v, ok := obj.(visible)

	return !ok || v.VisibleTo(p)
}
