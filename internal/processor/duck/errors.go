package duck

import "errors"

// ErrCreateTableNoColumnInData сообщает, что таблицу нельзя создать без столбцов.
var ErrCreateTableNoColumnInData = errors.New(
	"no column in data to create table",
)

// ErrInvalidBase64 означает нарушение канонической записи Base64.
var ErrInvalidBase64 = errors.New("duckdb: invalid base64")

// ErrInvalidUTF8 означает, что декодированные байты не образуют текст UTF-8.
var ErrInvalidUTF8 = errors.New("duckdb: invalid UTF-8")
