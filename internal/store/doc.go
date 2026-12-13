// Package store provides PostgreSQL storage for reports, schedules, chats,
// users, scripts, secrets, and sent messages.
//
// [ReportStore] assembles complete reports from related rows and persists a
// report with its dependencies in one transaction. Other stores expose the
// operations needed by report generation, delivery, and administration.
// [ExecTx] runs a set of typed queries in one transaction. Missing rows are
// translated to the domain's not-found error at the storage boundary.
package store
