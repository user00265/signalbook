package model

import "time"

// OQRS request lifecycle statuses.
const (
	OQRSStatusOpen     = "open"
	OQRSStatusNIL      = "nil"
	OQRSStatusPending  = "pending"
	OQRSStatusDone     = "done"
	OQRSStatusRejected = "rejected"
)

// OQRS delivery route codes matching ADIF QSL_SENT_VIA.
const (
	OQRSRouteBureau     = "B"
	OQRSRouteDirect     = "D"
	OQRSRouteElectronic = "E"
)

// OQRSRequest records a public QSL or Not-in-Log request owned by a logbook.
type OQRSRequest struct {
	ID                   string    `gorm:"type:char(36);primaryKey" json:"id"`
	LogbookID            string    `gorm:"type:char(36);not null;index:idx_oqrs_logbook_status,priority:1" json:"logbook_id"`
	QSOID                *string   `gorm:"type:char(36);index" json:"qso_id,omitempty"`
	StationCallsign      string    `gorm:"type:varchar(32);not null;index" json:"station_callsign"`
	RequesterCallsign    string    `gorm:"type:varchar(32);not null;index" json:"requester_callsign"`
	QSODate              string    `gorm:"type:varchar(10);not null" json:"qso_date"`
	QSOTime              string    `gorm:"type:varchar(5);not null" json:"qso_time"`
	Band                 string    `gorm:"type:varchar(16);not null" json:"band"`
	Mode                 string    `gorm:"type:varchar(32);not null" json:"mode"`
	QSLRoute             string    `gorm:"type:varchar(4);not null;default:''" json:"qsl_route"`
	Status               string    `gorm:"type:varchar(16);not null;index:idx_oqrs_logbook_status,priority:2" json:"status"`
	RequesterEmail       string    `gorm:"type:text;not null" encrypt:"true" json:"requester_email"`
	MailingAddress       string    `gorm:"type:text;not null" encrypt:"true" json:"mailing_address"`
	Note                 string    `gorm:"type:text;not null" json:"note"`
	IsRerequest          bool      `gorm:"not null;default:false" json:"is_rerequest"`
	RerequestReason      string    `gorm:"type:text;not null" json:"rerequest_reason"`
	AutoCompleteProvider string    `gorm:"type:varchar(16);not null;default:''" json:"auto_complete_provider"`
	CreatedAt            time.Time `gorm:"not null;index" json:"created_at"`
	UpdatedAt            time.Time `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for OQRSRequest.
func (OQRSRequest) TableName() string {
	return "oqrs_requests"
}
