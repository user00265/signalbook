package lotw

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"

	gabbi "github.com/user00265/go-gabbi"
	"github.com/user00265/go-gabbi/service"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/store/model"
)

// CertSummary is a safe, JSON-serializable view of a stored LoTW callsign certificate.
type CertSummary struct {
	ID               string     `json:"id"`
	Callsign         string     `json:"callsign"`
	DXCC             int        `json:"dxcc"`
	Serial           string     `json:"serial"`
	Status           string     `json:"status"`
	QSOStartDate     *time.Time `json:"qso_start_date,omitempty"`
	QSOEndDate       *time.Time `json:"qso_end_date,omitempty"`
	NotBefore        time.Time  `json:"not_before"`
	NotAfter         time.Time  `json:"not_after"`
	DaysUntilExpiry  int        `json:"days_until_expiry"`
	ExpiringSoon     bool       `json:"expiring_soon"`
	Expired          bool       `json:"expired"`
	LastUploadAt     *time.Time `json:"last_upload_at,omitempty"`
	LastUploadStatus string     `json:"last_upload_status,omitempty"`
}

// ImportPKCS12 validates a .p12 callsign certificate exported from TrustedQSL,
// extracts its metadata, and stores it encrypted at rest in lotw_certs.
func (s *Service) ImportPKCS12(
	ctx context.Context,
	ownerType, ownerID string,
	p12Bytes []byte,
	password string,
) (CertSummary, error) {
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	if ownerType == "" || ownerID == "" {
		return CertSummary{}, fmt.Errorf("%w: owner_type and owner_id are required", ErrInvalidInput)
	}
	if len(p12Bytes) == 0 {
		return CertSummary{}, fmt.Errorf("%w: empty pkcs12 data", ErrInvalidInput)
	}

	cred, _, err := gabbi.LoadPKCS12(p12Bytes, password)
	if err != nil {
		return CertSummary{}, fmt.Errorf("lotw: validate pkcs12: %w", err)
	}

	now := time.Now().UTC()
	certID, err := id.New()
	if err != nil {
		return CertSummary{}, fmt.Errorf("lotw: generate cert id: %w", err)
	}

	certRow := buildCertModel(certID, ownerType, ownerID, cred.Cert, p12Bytes, password, now)
	if err := s.db.WithContext(ctx).Create(&certRow).Error; err != nil {
		return CertSummary{}, fmt.Errorf("lotw: save certificate: %w", err)
	}

	s.logger.InfoContext(ctx, "imported LoTW callsign certificate",
		"cert_id", certRow.ID,
		"callsign", certRow.Callsign,
		"dxcc", certRow.DXCC,
		"serial", certRow.Serial,
	)
	return summarizeCert(certRow, now), nil
}

// ListCerts returns safe metadata summaries for all LoTW certificates owned by (ownerType, ownerID).
func (s *Service) ListCerts(ctx context.Context, ownerType, ownerID string) ([]CertSummary, error) {
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	if ownerType == "" || ownerID == "" {
		return nil, fmt.Errorf("%w: owner_type and owner_id are required", ErrInvalidInput)
	}

	var rows []model.LoTWCert
	if err := s.db.WithContext(ctx).
		Where("owner_type = ? AND owner_id = ?", ownerType, ownerID).
		Order("callsign ASC, not_after DESC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("lotw: list certificates: %w", err)
	}

	now := time.Now().UTC()
	out := make([]CertSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, summarizeCert(r, now))
	}
	return out, nil
}

// DeleteCert removes a LoTW callsign certificate owned by (ownerType, ownerID).
func (s *Service) DeleteCert(ctx context.Context, ownerType, ownerID, certID string) error {
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	certID = strings.TrimSpace(certID)
	if ownerType == "" || ownerID == "" || certID == "" {
		return fmt.Errorf("%w: owner_type, owner_id, and cert_id are required", ErrInvalidInput)
	}

	res := s.db.WithContext(ctx).
		Where("id = ? AND owner_type = ? AND owner_id = ?", certID, ownerType, ownerID).
		Delete(&model.LoTWCert{})
	if res.Error != nil {
		return fmt.Errorf("lotw: delete certificate: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}

	s.logger.InfoContext(ctx, "deleted LoTW callsign certificate", "cert_id", certID)
	return nil
}

// RequestRenewal builds a signed .tq5 renewal request for an active, unexpired certificate,
// submits it to LoTW, and persists the generated RSA private key (encrypted at rest) until
// the issued .tq6 is uploaded and paired via PairTQ6.
//
// Expired certificates cannot be renewed and are rejected with ErrCertExpired.
func (s *Service) RequestRenewal(
	ctx context.Context,
	ownerType, ownerID, certID string,
	email string,
) (model.LoTWPendingRenewal, error) {
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	certID = strings.TrimSpace(certID)
	email = strings.TrimSpace(email)
	if ownerType == "" || ownerID == "" || certID == "" || email == "" {
		return model.LoTWPendingRenewal{}, fmt.Errorf("%w: owner_type, owner_id, cert_id, and email are required", ErrInvalidInput)
	}

	var certRow model.LoTWCert
	err := s.db.WithContext(ctx).
		Where("id = ? AND owner_type = ? AND owner_id = ?", certID, ownerType, ownerID).
		First(&certRow).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.LoTWPendingRenewal{}, ErrNotFound
		}
		return model.LoTWPendingRenewal{}, fmt.Errorf("lotw: load certificate: %w", err)
	}

	now := time.Now().UTC()
	if !certRow.NotAfter.IsZero() && now.After(certRow.NotAfter.UTC()) {
		return model.LoTWPendingRenewal{}, ErrCertExpired
	}

	cred, _, err := gabbi.LoadPKCS12(certRow.P12Data, certRow.P12Password)
	if err != nil {
		return model.LoTWPendingRenewal{}, fmt.Errorf("lotw: load certificate pkcs12: %w", err)
	}
	if cred.Cert != nil && cred.Cert.X509 != nil && now.After(cred.Cert.X509.NotAfter.UTC()) {
		return model.LoTWPendingRenewal{}, ErrCertExpired
	}

	req := buildRenewalRequest(cred, email)
	tq5Bytes, privKey, err := s.buildRequestWithConfigRetry(ctx, req)
	if err != nil {
		return model.LoTWPendingRenewal{}, fmt.Errorf("lotw: build renewal request: %w", err)
	}

	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(privKey),
	})

	pendingID, err := id.New()
	if err != nil {
		return model.LoTWPendingRenewal{}, fmt.Errorf("lotw: generate pending renewal id: %w", err)
	}

	pending := model.LoTWPendingRenewal{
		ID:            pendingID,
		OwnerType:     ownerType,
		OwnerID:       ownerID,
		Callsign:      strings.ToUpper(strings.TrimSpace(cred.Cert.Callsign)),
		DXCC:          cred.Cert.DXCC,
		SourceCertID:  certRow.ID,
		PrivateKeyPEM: string(pemBytes),
		CreatedAt:     now,
	}
	if err := s.db.WithContext(ctx).Create(&pending).Error; err != nil {
		return model.LoTWPendingRenewal{}, fmt.Errorf("lotw: save pending renewal: %w", err)
	}

	filename := strings.ToLower(cred.Cert.Callsign) + ".tq5"
	uploadRes, err := s.client.Upload(ctx, bytes.NewReader(tq5Bytes), filename, service.RequestUpload)
	if err != nil {
		s.deletePendingRenewalAfterUploadError(ctx, pending.ID)
		return model.LoTWPendingRenewal{}, fmt.Errorf("lotw: submit renewal request: %w", err)
	}

	s.logger.InfoContext(ctx, "submitted LoTW certificate renewal request",
		"pending_id", pending.ID,
		"source_cert_id", certRow.ID,
		"callsign", pending.Callsign,
		"message", uploadRes.Message,
	)
	return pending, nil
}

// PendingRequestSummary is the non-secret metadata for an awaiting .tq5 certificate request.
type PendingRequestSummary struct {
	ID           string    `json:"id"`
	Callsign     string    `json:"callsign"`
	DXCC         int       `json:"dxcc"`
	SourceCertID string    `json:"source_cert_id,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// NewCertRequestInput holds operator details for building and submitting a new LoTW .tq5 CSR.
type NewCertRequestInput struct {
	Callsign     string
	DXCC         int
	Name         string
	Email        string
	Address1     string
	Address2     string
	City         string
	State        string
	Postal       string
	Country      string
	QSONotBefore time.Time
	QSONotAfter  time.Time
}

// ListPendingRequests returns all pending .tq5 requests (new or renewal) awaiting a .tq6 response.
func (s *Service) ListPendingRequests(ctx context.Context, ownerType, ownerID string) ([]PendingRequestSummary, error) {
	var rows []model.LoTWPendingRenewal
	if err := s.db.WithContext(ctx).
		Where("owner_type = ? AND owner_id = ?", strings.TrimSpace(ownerType), strings.TrimSpace(ownerID)).
		Order("created_at DESC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("lotw: list pending requests: %w", err)
	}
	out := make([]PendingRequestSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, PendingRequestSummary{
			ID:           r.ID,
			Callsign:     r.Callsign,
			DXCC:         r.DXCC,
			SourceCertID: r.SourceCertID,
			CreatedAt:    r.CreatedAt,
		})
	}
	return out, nil
}

// CreateCertRequest generates a new RSA key pair and unsigned .tq5 certificate request,
// uploads it to ARRL LoTW, and stores the encrypted private key until the .tq6 arrives.
func (s *Service) CreateCertRequest(
	ctx context.Context,
	ownerType, ownerID string,
	in NewCertRequestInput,
) (PendingRequestSummary, error) {
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	callsign := strings.ToUpper(strings.TrimSpace(in.Callsign))
	name := strings.TrimSpace(in.Name)
	email := strings.TrimSpace(in.Email)
	if ownerType == "" || ownerID == "" || callsign == "" || name == "" || email == "" || in.DXCC <= 0 {
		return PendingRequestSummary{}, fmt.Errorf("%w: callsign, dxcc, name, and email are required", ErrInvalidInput)
	}

	qsoStart := in.QSONotBefore
	if qsoStart.IsZero() {
		qsoStart = time.Now().UTC()
	}
	req := gabbi.Request{
		Kind:         gabbi.NewRequest,
		Callsign:     callsign,
		DXCC:         in.DXCC,
		Name:         name,
		Email:        email,
		Address1:     strings.TrimSpace(in.Address1),
		Address2:     strings.TrimSpace(in.Address2),
		City:         strings.TrimSpace(in.City),
		State:        strings.TrimSpace(in.State),
		Postal:       strings.TrimSpace(in.Postal),
		Country:      strings.TrimSpace(in.Country),
		QSONotBefore: gabbi.Date{Year: qsoStart.Year(), Month: qsoStart.Month(), Day: qsoStart.Day()},
	}
	if !in.QSONotAfter.IsZero() {
		req.QSONotAfter = gabbi.Date{Year: in.QSONotAfter.Year(), Month: in.QSONotAfter.Month(), Day: in.QSONotAfter.Day()}
	}

	tq5Bytes, privKey, err := s.buildRequestWithConfigRetry(ctx, req)
	if err != nil {
		return PendingRequestSummary{}, fmt.Errorf("lotw: build certificate request: %w", err)
	}

	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(privKey),
	})

	pendingID, err := id.New()
	if err != nil {
		return PendingRequestSummary{}, fmt.Errorf("lotw: generate pending request id: %w", err)
	}

	now := time.Now().UTC()
	pending := model.LoTWPendingRenewal{
		ID:            pendingID,
		OwnerType:     ownerType,
		OwnerID:       ownerID,
		Callsign:      callsign,
		DXCC:          in.DXCC,
		SourceCertID:  "",
		PrivateKeyPEM: string(pemBytes),
		CreatedAt:     now,
	}
	if err := s.db.WithContext(ctx).Create(&pending).Error; err != nil {
		return PendingRequestSummary{}, fmt.Errorf("lotw: save pending certificate request: %w", err)
	}

	filename := strings.ToLower(callsign) + ".tq5"
	uploadRes, err := s.client.Upload(ctx, bytes.NewReader(tq5Bytes), filename, service.RequestUpload)
	if err != nil {
		s.deletePendingRenewalAfterUploadError(ctx, pending.ID)
		return PendingRequestSummary{}, fmt.Errorf("lotw: submit certificate request: %w", err)
	}

	s.logger.InfoContext(ctx, "submitted new LoTW certificate request",
		"pending_id", pending.ID,
		"callsign", pending.Callsign,
		"dxcc", pending.DXCC,
		"message", uploadRes.Message,
	)
	return PendingRequestSummary{
		ID:        pending.ID,
		Callsign:  pending.Callsign,
		DXCC:      pending.DXCC,
		CreatedAt: pending.CreatedAt,
	}, nil
}

// PairTQ6 parses an ARRL .tq6 response, pairs its user certificate with a matching
// pending renewal private key for (ownerType, ownerID), exports a .p12 bundle,
// stores the new LoTWCert, and removes the consumed pending renewal row.
func (s *Service) PairTQ6(
	ctx context.Context,
	ownerType, ownerID string,
	tq6Bytes []byte,
) (CertSummary, error) {
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	if ownerType == "" || ownerID == "" {
		return CertSummary{}, fmt.Errorf("%w: owner_type and owner_id are required", ErrInvalidInput)
	}
	if len(tq6Bytes) == 0 {
		return CertSummary{}, fmt.Errorf("%w: empty tq6 data", ErrInvalidInput)
	}

	tq6, err := gabbi.ParseTQ6(bytes.NewReader(tq6Bytes))
	if err != nil {
		return CertSummary{}, fmt.Errorf("lotw: parse tq6: %w", err)
	}
	if len(tq6.Users) == 0 {
		return CertSummary{}, fmt.Errorf("lotw: tq6 contains no user certificate: %w", gabbi.ErrNoCertificate)
	}

	var pendings []model.LoTWPendingRenewal
	if err := s.db.WithContext(ctx).
		Where("owner_type = ? AND owner_id = ?", ownerType, ownerID).
		Order("created_at DESC").
		Find(&pendings).Error; err != nil {
		return CertSummary{}, fmt.Errorf("lotw: load pending renewals: %w", err)
	}

	var (
		matchedCred    gabbi.Credential
		matchedPending *model.LoTWPendingRenewal
	)
	for i := range pendings {
		key, keyErr := parseRSAPrivateKeyPEM(pendings[i].PrivateKeyPEM)
		if keyErr != nil {
			s.logger.WarnContext(ctx, "skipping unreadable pending renewal key",
				"pending_id", pendings[i].ID,
				"error", keyErr,
			)
			continue
		}
		cred, pairErr := gabbi.Pair(tq6.Users, key)
		if pairErr == nil {
			matchedCred = cred
			matchedPending = &pendings[i]
			break
		}
	}
	if matchedPending == nil {
		return CertSummary{}, ErrNoMatchingPending
	}

	chain := make([]*x509.Certificate, 0, len(tq6.CAs)+len(tq6.Roots))
	chain = append(chain, tq6.CAs...)
	chain = append(chain, tq6.Roots...)

	p12Bytes, err := gabbi.ExportPKCS12(matchedCred, chain, "")
	if err != nil {
		return CertSummary{}, fmt.Errorf("lotw: export paired pkcs12: %w", err)
	}

	now := time.Now().UTC()
	certID, err := id.New()
	if err != nil {
		return CertSummary{}, fmt.Errorf("lotw: generate cert id: %w", err)
	}

	newCert := buildCertModel(certID, ownerType, ownerID, matchedCred.Cert, p12Bytes, "", now)

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&newCert).Error; err != nil {
			return fmt.Errorf("save paired certificate: %w", err)
		}
		if matchedPending.SourceCertID != "" {
			if err := tx.Model(&model.LoTWCert{}).
				Where("id = ? AND owner_type = ? AND owner_id = ?", matchedPending.SourceCertID, ownerType, ownerID).
				Updates(map[string]any{
					"status":     "superseded",
					"updated_at": now,
				}).Error; err != nil {
				return fmt.Errorf("mark superseded certificate: %w", err)
			}
		}
		if err := tx.Where("id = ?", matchedPending.ID).Delete(&model.LoTWPendingRenewal{}).Error; err != nil {
			return fmt.Errorf("delete pending renewal: %w", err)
		}
		return nil
	})
	if err != nil {
		return CertSummary{}, fmt.Errorf("lotw: commit paired certificate: %w", err)
	}

	s.logger.InfoContext(ctx, "paired LoTW certificate from tq6",
		"cert_id", newCert.ID,
		"callsign", newCert.Callsign,
		"serial", newCert.Serial,
		"pending_id", matchedPending.ID,
	)
	return summarizeCert(newCert, now), nil
}

func buildCertModel(
	certID, ownerType, ownerID string,
	cert *gabbi.Certificate,
	p12Bytes []byte,
	password string,
	now time.Time,
) model.LoTWCert {
	serial := ""
	var notBefore, notAfter time.Time
	if cert.X509 != nil {
		if cert.X509.SerialNumber != nil {
			serial = cert.X509.SerialNumber.String()
		}
		notBefore = cert.X509.NotBefore.UTC()
		notAfter = cert.X509.NotAfter.UTC()
	}

	status := "active"
	if !notAfter.IsZero() && now.After(notAfter) {
		status = "expired"
	}

	p12Copy := make([]byte, len(p12Bytes))
	copy(p12Copy, p12Bytes)

	return model.LoTWCert{
		ID:           certID,
		OwnerType:    ownerType,
		OwnerID:      ownerID,
		Callsign:     strings.ToUpper(strings.TrimSpace(cert.Callsign)),
		DXCC:         cert.DXCC,
		Serial:       serial,
		Status:       status,
		QSOStartDate: gabbiDateToTimePtr(cert.QSONotBefore),
		QSOEndDate:   gabbiDateToTimePtr(cert.QSONotAfter),
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		P12Data:      p12Copy,
		P12Password:  password,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}

func summarizeCert(c model.LoTWCert, now time.Time) CertSummary {
	nowUTC := now.UTC()
	notAfter := c.NotAfter.UTC()

	var (
		days         int
		expired      bool
		expiringSoon bool
	)
	if !notAfter.IsZero() {
		days = int(notAfter.Sub(nowUTC) / (24 * time.Hour))
		expired = nowUTC.After(notAfter)
		expiringSoon = !expired && days <= expiringSoonDays
	}

	status := c.Status
	if status == "" {
		status = "active"
	}

	return CertSummary{
		ID:               c.ID,
		Callsign:         c.Callsign,
		DXCC:             c.DXCC,
		Serial:           c.Serial,
		Status:           status,
		QSOStartDate:     c.QSOStartDate,
		QSOEndDate:       c.QSOEndDate,
		NotBefore:        c.NotBefore.UTC(),
		NotAfter:         notAfter,
		DaysUntilExpiry:  days,
		ExpiringSoon:     expiringSoon,
		Expired:          expired,
		LastUploadAt:     c.LastUploadAt,
		LastUploadStatus: c.LastUploadStatus,
	}
}

func (s *Service) buildRequestWithConfigRetry(
	ctx context.Context,
	req gabbi.Request,
) ([]byte, *rsa.PrivateKey, error) {
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return nil, nil, err
	}

	tq5Bytes, privKey, err := gabbi.BuildRequest(cfg, req, s.ident(), rand.Reader)
	if err == nil || !errors.Is(err, gabbi.ErrConfigOutdated) || s.refData == nil {
		return tq5Bytes, privKey, err
	}

	s.logger.WarnContext(ctx, "LoTW config outdated while building request, refreshing", "error", err)
	if syncErr := s.refreshConfig(ctx); syncErr != nil {
		return nil, nil, fmt.Errorf("refresh outdated config: %w", syncErr)
	}
	cfg, err = s.loadConfig(ctx)
	if err != nil {
		return nil, nil, err
	}
	return gabbi.BuildRequest(cfg, req, s.ident(), rand.Reader)
}

func (s *Service) deletePendingRenewalAfterUploadError(ctx context.Context, pendingID string) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.db.WithContext(cleanupCtx).
		Where("id = ?", pendingID).
		Delete(&model.LoTWPendingRenewal{}).Error; err != nil {
		s.logger.WarnContext(cleanupCtx, "failed to delete pending LoTW renewal after upload error",
			"pending_id", pendingID,
			"error", err,
		)
	}
}

func buildRenewalRequest(cred gabbi.Credential, email string) gabbi.Request {
	subj := cred.Cert.X509.Subject
	name := strings.TrimSpace(subj.CommonName)
	if name == "" {
		name = cred.Cert.Callsign
	}
	address1 := firstNonEmpty(subj.StreetAddress, "N/A")
	city := firstNonEmpty(subj.Locality, "N/A")
	state := firstNonEmpty(subj.Province, "")
	postal := firstNonEmpty(subj.PostalCode, "")
	country := firstNonEmpty(subj.Country, "US")

	qsoStart := cred.Cert.QSONotBefore
	if qsoStart.IsZero() {
		qsoStart = gabbi.Date{Year: 1945, Month: time.November, Day: 15}
	}

	return gabbi.Request{
		Kind:         gabbi.Renewal,
		Callsign:     cred.Cert.Callsign,
		Name:         name,
		Email:        email,
		Address1:     address1,
		City:         city,
		State:        state,
		Postal:       postal,
		Country:      country,
		DXCC:         cred.Cert.DXCC,
		QSONotBefore: qsoStart,
		QSONotAfter:  cred.Cert.QSONotAfter,
		Signer:       &cred,
	}
}

func firstNonEmpty(vals []string, fallback string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return fallback
}

func gabbiDateToTimePtr(d gabbi.Date) *time.Time {
	if d.IsZero() {
		return nil
	}
	t := time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
	return &t
}

func parseRSAPrivateKeyPEM(pemText string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return nil, errors.New("no PEM block found")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	rsaKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not RSA")
	}
	return rsaKey, nil
}
