package dto

type PostgresCompletionRequest struct {
	Connection string  `json:"connection"`
	Query      *string `json:"query"`
	Cursor     *int    `json:"cursor"`
}
