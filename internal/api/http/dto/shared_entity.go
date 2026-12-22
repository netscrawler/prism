package dto

import (
	"time"

	"prism/internal/shareddelivery"
)

type SharedEntityResponse struct {
	shareddelivery.Entity

	NextRuns []time.Time `json:"next_runs,omitzero"`
}

type SharedEntityDetail struct {
	SharedEntityResponse

	Usage shareddelivery.Usage `json:"usages"`
}

type UpdatedSharedEntity struct {
	SharedEntityResponse

	Reports []shareddelivery.Report `json:"affected_reports"`
}
