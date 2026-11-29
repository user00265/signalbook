// Package authz defines the single role-based access control policy for logbooks.
package authz

const (
	// RoleOfficer has full control over a logbook, its members, and its credentials.
	RoleOfficer = "officer"
	// RoleEditor can manage QSOs, ADIF imports/exports, and station locations.
	RoleEditor = "editor"
	// RoleOperator can view the logbook, log QSOs, edit their own QSOs, and export ADIF.
	RoleOperator = "operator"
	// RoleViewer has read-only access to the logbook and ADIF export.
	RoleViewer = "viewer"
)

const (
	ActionViewLogbook       = "view_logbook"
	ActionLogQSO            = "log_qso"
	ActionEditOwnQSO        = "edit_own_qso"
	ActionEditAnyQSO        = "edit_any_qso"
	ActionDeleteQSO         = "delete_qso"
	ActionImportADIF        = "import_adif"
	ActionExportADIF        = "export_adif"
	ActionManageLocations   = "manage_locations"
	ActionManageMembers     = "manage_members"
	ActionManageLogbook     = "manage_logbook"
	ActionManageCredentials = "manage_credentials"
	ActionManageOQRS        = "manage_oqrs"
)

var rolePermissions = map[string]map[string]bool{
	RoleOfficer: {
		ActionViewLogbook:       true,
		ActionLogQSO:            true,
		ActionEditOwnQSO:        true,
		ActionEditAnyQSO:        true,
		ActionDeleteQSO:         true,
		ActionImportADIF:        true,
		ActionExportADIF:        true,
		ActionManageLocations:   true,
		ActionManageMembers:     true,
		ActionManageLogbook:     true,
		ActionManageCredentials: true,
		ActionManageOQRS:        true,
	},
	RoleEditor: {
		ActionViewLogbook:     true,
		ActionLogQSO:          true,
		ActionEditOwnQSO:      true,
		ActionEditAnyQSO:      true,
		ActionDeleteQSO:       true,
		ActionImportADIF:      true,
		ActionExportADIF:      true,
		ActionManageLocations: true,
		ActionManageOQRS:      true,
	},
	RoleOperator: {
		ActionViewLogbook: true,
		ActionLogQSO:      true,
		ActionEditOwnQSO:  true,
		ActionExportADIF:  true,
	},
	RoleViewer: {
		ActionViewLogbook: true,
		ActionExportADIF:  true,
	},
}

// IsValidRole reports whether role is a recognized logbook role.
func IsValidRole(role string) bool {
	_, ok := rolePermissions[role]
	return ok
}

// Can reports whether role is permitted to perform action.
func Can(role, action string) bool {
	perms, ok := rolePermissions[role]
	if !ok {
		return false
	}
	return perms[action]
}
