package models

// SchedulerStatus описывает состояние применения расписания для ЛК.
type SchedulerStatus struct {
	DesiredRevision int64  `json:"desired_revision"`
	AppliedRevision int64  `json:"applied_revision"`
	State           string `json:"state"`
}
