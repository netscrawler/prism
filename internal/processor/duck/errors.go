package duck

import "errors"

// ErrCreateTableNoColumnInData сообщает, что таблицу нельзя создать без столбцов.
var ErrCreateTableNoColumnInData = errors.New(
	"no column in data to create table",
)
