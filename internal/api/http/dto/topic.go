package dto

import (
	"prism/internal/shareddelivery"
)

type TopicList struct {
	Items    []shareddelivery.Topic `json:"items"`
	Complete bool                   `json:"complete"`
	Creation string                 `json:"creation"`
}

type CreateTopicRequest struct {
	Name string `json:"name"`
}
