package auth

// ObjectActions — доступные операции, а не отдельные флаги назначений.
type ObjectActions struct {
	View   bool `json:"view"`
	Use    bool `json:"use"`
	Edit   bool `json:"edit"`
	Manage bool `json:"manage"`
}

// NewObjectActions запрещает слепую запись и разрешает управление владельцу и администратору.
func NewObjectActions(mask int32, manager bool) ObjectActions {
	edit := mask&5 == 5

	return ObjectActions{
		View:   mask&1 != 0,
		Use:    mask&2 != 0,
		Edit:   edit,
		Manage: manager && edit,
	}
}
