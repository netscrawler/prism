package evaluator

// Значения ниже задают специальные выражения проверки отчёта.
const (
	// AlwaysTrueExpr разрешает отправку отчёта без вычисления CEL-выражения.
	AlwaysTrueExpr = "[*]"
	// AlwaysFalseExpr запрещает отправку отчёта без вычисления CEL-выражения.
	AlwaysFalseExpr = "[!*]"
)
