package auth

import (
	"fmt"
	"slices"
)

// Perm — именованное право матрицы ролей или дополнительное полномочие.
type Perm string

// Константы ниже задают роли и разрешения учётных записей.
const (
	// PermSelfManage — свой профиль: свои сессии, API-токены, пароль,
	// привязка Telegram, а также /me и /logout.
	PermSelfManage Perm = "self.manage"
	// PermUsersManage — учётки, роли, полномочия, группы доступа
	// (создание, правка, удаление), сопоставление с AD.
	PermUsersManage Perm = "users.manage"
	// PermAuditRead разрешает читать журнал аудита.
	PermAuditRead Perm = "audit.read"
	// PermSystemStatusRead разрешает читать системную диагностику.
	PermSystemStatusRead Perm = "system_status.read"
	// PermIntegrationsManage разрешает читать, проверять и изменять настройки интеграций.
	PermIntegrationsManage Perm = "integrations.manage"
	// PermGroupsRead — чтение списка групп доступа: editor
	// видит группы, чтобы назначать доступ; полные объекты — только admin.
	PermGroupsRead Perm = "groups.read"
	// PermConnectionsRead разрешает читать подключения и их связи.
	PermConnectionsRead Perm = "connections.read"
	// PermConnectionsManage разрешает изменять подключения.
	PermConnectionsManage Perm = "connections.manage"
	// PermSecretsRead разрешает читать метаданные секретов.
	PermSecretsRead Perm = "secrets.read"
	// PermSecretsManage разрешает создавать, заменять и удалять секреты.
	PermSecretsManage Perm = "secrets.manage"
	// PermReportsRead разрешает читать доступные отчёты.
	PermReportsRead Perm = "reports.read"
	// PermReportsWrite разрешает создавать и редактировать отчёты.
	PermReportsWrite Perm = "reports.write"
	// PermReportsManage разрешает восстанавливать и окончательно удалять отчёты.
	PermReportsManage Perm = "reports.manage"
	// PermScriptsRead разрешает читать библиотеку Lua-скриптов.
	PermScriptsRead Perm = "scripts.read"
	// PermScriptsManage разрешает изменять библиотеку Lua-скриптов.
	PermScriptsManage Perm = "scripts.manage"
	// PermEditorContractsRead разрешает читать контракты редактора отчётов.
	PermEditorContractsRead Perm = "editor_contracts.read"

	// PermSharedEntitiesRead разрешает читать справочники доставки и расписания.
	PermSharedEntitiesRead Perm = "shared_entities.read"

	// PermManageDelivery — полномочие рассылок: получатели, чаты, кроны
	// Строка хранится в accounts.permissions.
	PermManageDelivery Perm = "manage_delivery"
	// PermPublishReports — полномочие публикации: признак «для всех»
	// и публичные ссылки.
	PermPublishReports Perm = "publish_reports"
)

// Роли матрицы: в БД и Principal роль хранится строкой.
const (
	// RoleAdmin — роль администратора.
	RoleAdmin = "admin"
	// RoleEditor — роль редактора.
	RoleEditor = "editor"
	// RoleViewer — роль наблюдателя.
	RoleViewer = "viewer"
)

// IsEditorOrAdmin проверяет роль для управления отчётами в Telegram.
func IsEditorOrAdmin(p Principal) bool {
	return p.Role == RoleEditor || p.Role == RoleAdmin
}

// Матрица прав связывает право с ролями. Роль лежит в Principal
// и читается из БД при каждом Authenticate, поэтому право вычисляется по
// текущему состоянию учётки на каждом запросе: понижение роли действует
// уже на следующий запрос.
var permRoles = map[Perm][]string{ //nolint:exhaustive // полномочия матрицей не назначаются — они в capabilityPerms
	PermSelfManage:          {RoleAdmin, RoleEditor, RoleViewer},
	PermUsersManage:         {RoleAdmin},
	PermAuditRead:           {RoleAdmin},
	PermSystemStatusRead:    {RoleAdmin},
	PermIntegrationsManage:  {RoleAdmin},
	PermGroupsRead:          {RoleAdmin, RoleEditor},
	PermConnectionsRead:     {RoleAdmin, RoleEditor},
	PermConnectionsManage:   {RoleAdmin, RoleEditor},
	PermSecretsRead:         {RoleAdmin, RoleEditor},
	PermSecretsManage:       {RoleAdmin, RoleEditor},
	PermReportsRead:         {RoleAdmin, RoleEditor, RoleViewer},
	PermReportsWrite:        {RoleAdmin, RoleEditor},
	PermReportsManage:       {RoleAdmin},
	PermScriptsRead:         {RoleAdmin, RoleEditor},
	PermScriptsManage:       {RoleAdmin, RoleEditor},
	PermEditorContractsRead: {RoleAdmin, RoleEditor},
	PermSharedEntitiesRead:  {RoleAdmin, RoleEditor},
}

// capabilityPerms — полномочия: фиксированный набор из двух
// прав, хранящихся в accounts.permissions. В отличие от прав матрицы они
// проверяются не по роли, а по эффективным полномочиям Principal'а
// (EffectivePermissions): admin имеет оба неявно, editor — назначенные,
// остальные — никаких.
var capabilityPerms = []Perm{PermManageDelivery, PermPublishReports}

// isCapability — perm является полномочием, а не правом матрицы.
func isCapability(perm Perm) bool {
	return slices.Contains(capabilityPerms, perm)
}

// Allowed — разрешено ли role право perm по матрице; неизвестная роль
// или право не разрешены. Полномочия матрицей не назначаются.
func Allowed(role string, perm Perm) bool {
	roles, ok := permRoles[perm]
	if !ok {
		return false
	}

	return slices.Contains(roles, role)
}

// Known — право perm объявлено в матрице или является полномочием
// (проверка реестра маршрутов на опечатки в правах).
func Known(perm Perm) bool {
	if isCapability(perm) {
		return true
	}

	_, ok := permRoles[perm]

	return ok
}

// HasPerm reports whether principal has matrix permission or capability.
func HasPerm(p Principal, perm Perm) bool {
	if isCapability(perm) {
		return slices.Contains(p.Permissions, string(perm))
	}

	return Allowed(p.Role, perm)
}

// ValidatePermissions проверяет назначаемый учётке набор полномочий
// : полномочия назначаются только editor, значения — из
// фиксированного набора, без дубликатов. nil — набор корректен, иначе
// *httplib.HTTPError 422 validation_failed с полем permissions.
func ValidatePermissions(role string, perms []string) error {
	if len(perms) == 0 {
		return nil
	}

	if role != RoleEditor {
		return permValidationErr(
			"role",
			"permissions are granted only to the editor role",
		)
	}

	seen := make(map[string]struct{}, len(perms))
	for _, perm := range perms {
		if !isCapability(Perm(perm)) {
			return permValidationErr(
				"unknown",
				fmt.Sprintf("unknown permission %q", perm),
			)
		}

		if _, dup := seen[perm]; dup {
			return permValidationErr(
				"duplicate",
				fmt.Sprintf("duplicate permission %q", perm),
			)
		}

		seen[perm] = struct{}{}
	}

	return nil
}

// permValidationErr — создаёт ошибку проверки полномочия.
func permValidationErr(code, message string) *ValidationError {
	return invalidFieldErrWithResponse(
		"invalid permissions", "permissions", code, message,
	)
}
