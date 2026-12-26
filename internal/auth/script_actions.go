package auth

// ScriptActions — доступные операции, а не отдельные флаги назначений.
type ScriptActions struct {
	View   bool `json:"view"`
	Use    bool `json:"use"`
	Edit   bool `json:"edit"`
	Manage bool `json:"manage"`
}

// NewScriptActions запрещает слепую запись и оставляет управление владельцу.
func NewScriptActions(mask int32, owner bool) ScriptActions {
	edit := mask&5 == 5

	return ScriptActions{
		View:   mask&1 != 0,
		Use:    mask&2 != 0,
		Edit:   edit,
		Manage: owner && edit,
	}
}
