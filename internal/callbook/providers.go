package callbook

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/user00265/signalbook/internal/httpx"
)

const (
	qrzComBaseURL       = "https://xmldata.qrz.com/xml/current/"
	qrzRuLoginURL       = "https://api.qrz.ru/login"
	qrzRuCallURL        = "https://api.qrz.ru/callsign"
	hamQTHV2LoginURL    = "https://www.hamqth.com/api/v2/login"
	hamQTHV2CallURLFmt  = "https://www.hamqth.com/api/v2/callbook/%s"
	callookURLFmt       = "https://callook.info/%s/json"
	qrzNonSubWarning    = "QRZ.com account is a non-subscriber; XML lookups return limited data."
	maxResponseBytes      = 1 << 20 // 1 MiB
	hamQTHSafetyMargin    = 5 * time.Minute
	hamQTHDefaultCooldown = 10 * time.Minute
)

var (
	errSessionExpired = errors.New("callbook: session expired")
	errCallookSkipped = errors.New("callbook: callook skipped for non-US callsign")
	blockedUntilRe    = regexp.MustCompile(`(?i)blocked\s+until\s+(\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2})\s*UTC`)
)

// httpStatusError preserves status code, body, and Retry-After on non-2xx responses.
type httpStatusError struct {
	StatusCode int
	Body       []byte
	RetryAfter time.Duration
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("unexpected status %d", e.StatusCode)
}

// transientWarningError carries a user-facing warning for a temporary upstream failure
// that should not disable the provider account. When BlockedUntil is non-nil, the caller
// persists the cooldown on the provider account without disabling it.
type transientWarningError struct {
	Message      string
	Err          error
	BlockedUntil *time.Time
}

func (e *transientWarningError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

func (e *transientWarningError) Unwrap() error {
	return e.Err
}

// authError indicates an upstream callbook provider rejected credentials,
// subscription access, or temporarily blocked the account.
type authError struct {
	Provider     string
	Message      string
	BlockedUntil *time.Time
}

func (e *authError) Error() string {
	return fmt.Sprintf("%s auth failed: %s", e.Provider, e.Message)
}

func newAuthError(provider, msg string) *authError {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		msg = "authentication rejected"
	}
	blockedUntil := parseBlockedUntil(msg)
	if blockedUntil == nil && strings.Contains(strings.ToLower(msg), "connection refused") {
		// Per QRZ XML spec 1.34: "Connection refused" means login will not succeed for at least 24 hours.
		t := time.Now().UTC().Add(24 * time.Hour)
		blockedUntil = &t
	}
	return &authError{
		Provider:     provider,
		Message:      msg,
		BlockedUntil: blockedUntil,
	}
}

func parseBlockedUntil(msg string) *time.Time {
	m := blockedUntilRe.FindStringSubmatch(msg)
	if len(m) < 2 {
		return nil
	}
	t, err := time.Parse("2006-01-02 15:04:05", m[1])
	if err != nil {
		return nil
	}
	utc := t.UTC()
	return &utc
}

func (s *Service) doRequest(ctx context.Context, method, endpoint string, body io.Reader, headers map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		var retryAfter time.Duration
		if ra, ok := httpx.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now()); ok {
			retryAfter = ra
		}
		return nil, &httpStatusError{
			StatusCode: resp.StatusCode,
			Body:       respBody,
			RetryAfter: retryAfter,
		}
	}
	return respBody, nil
}

func decodeXML(data []byte, dst any) error {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		switch strings.ToLower(strings.TrimSpace(charset)) {
		case "iso-8859-1", "latin1", "latin-1":
			return &latin1Reader{r: input}, nil
		default:
			return input, nil
		}
	}
	return dec.Decode(dst)
}

type latin1Reader struct {
	r   io.Reader
	buf [256]byte
	rem []byte
}

func (l *latin1Reader) Read(p []byte) (int, error) {
	if len(l.rem) > 0 {
		n := copy(p, l.rem)
		l.rem = l.rem[n:]
		return n, nil
	}
	n, err := l.r.Read(l.buf[:])
	if n == 0 {
		return 0, err
	}
	out := make([]byte, 0, n*2)
	for _, b := range l.buf[:n] {
		out = utf8.AppendRune(out, rune(b))
	}
	copied := copy(p, out)
	if copied < len(out) {
		l.rem = out[copied:]
	}
	return copied, err
}

type authResult struct {
	key      string
	ttl      time.Duration
	warnings []string
}

func (s *Service) refreshSession(
	ctx context.Context,
	provider, username, failedKey string,
	authFn func(context.Context) (authResult, error),
) (sessionEntry, error) {
	lock := s.authLockFor(provider, username)
	lock.Lock()
	defer lock.Unlock()

	// Double-check after acquiring the per-account lock in case another goroutine already refreshed.
	if existing, ok := s.getSession(provider, username); ok && existing.key != failedKey {
		return existing, nil
	}
	if failedKey != "" {
		s.clearSession(provider, username)
	}

	authRes, err := authFn(ctx)
	if err != nil {
		return sessionEntry{}, err
	}
	return s.setSession(provider, username, authRes.key, authRes.ttl, authRes.warnings), nil
}

func (s *Service) withSessionRetry(
	ctx context.Context,
	provider, username string,
	authFn func(context.Context) (authResult, error),
	queryFn func(context.Context, string) (Result, error),
) (Result, error) {
	entry, ok := s.getSession(provider, username)
	if !ok {
		var err error
		entry, err = s.refreshSession(ctx, provider, username, "", authFn)
		if err != nil {
			return Result{}, err
		}
	}

	res, err := queryFn(ctx, entry.key)
	if errors.Is(err, errSessionExpired) {
		entry, err = s.refreshSession(ctx, provider, username, entry.key, authFn)
		if err != nil {
			return Result{}, err
		}
		res, err = queryFn(ctx, entry.key)
	}
	if err != nil {
		return Result{}, err
	}
	if len(entry.warnings) > 0 {
		res.Warnings = mergeWarnings(entry.warnings, res.Warnings)
	}
	return res, nil
}

// --- QRZ.com XML API (v1.34) ---

type qrzComResponse struct {
	XMLName  xml.Name       `xml:"QRZDatabase"`
	Session  qrzComSession  `xml:"Session"`
	Callsign qrzComCallsign `xml:"Callsign"`
}

type qrzComSession struct {
	Key     string `xml:"Key"`
	SubExp  string `xml:"SubExp"`
	Message string `xml:"Message"`
	Error   string `xml:"Error"`
}

type qrzComCallsign struct {
	Call     string `xml:"call"`
	FName    string `xml:"fname"`
	Name     string `xml:"name"`
	Nickname string `xml:"nickname"`
	NameFmt  string `xml:"name_fmt"`
	Addr2    string `xml:"addr2"`
	State    string `xml:"state"`
	Country  string `xml:"country"`
	Land     string `xml:"land"`
	DXCC     string `xml:"dxcc"`
	Grid     string `xml:"grid"`
	County   string `xml:"county"`
	CQZone   string `xml:"cqzone"`
	ITUZone  string `xml:"ituzone"`
	IOTA     string `xml:"iota"`
	Lat      string `xml:"lat"`
	Lon      string `xml:"lon"`
	Email    string `xml:"email"`
	QSLMgr   string `xml:"qslmgr"`
	Image    string `xml:"image"`
}

func collectQRZSessionWarnings(sess qrzComSession) []string {
	var warnings []string
	if strings.EqualFold(strings.TrimSpace(sess.SubExp), "non-subscriber") {
		warnings = append(warnings, qrzNonSubWarning)
	}
	if msg := strings.TrimSpace(sess.Message); msg != "" {
		warnings = append(warnings, fmt.Sprintf("QRZ.com: %s", msg))
	}
	return warnings
}

func (s *Service) lookupQRZCom(ctx context.Context, username, password, call string) (Result, error) {
	authFn := func(ctx context.Context) (authResult, error) {
		form := url.Values{}
		form.Set("username", username)
		form.Set("password", password)
		form.Set("agent", s.agentString())

		body, err := s.doRequest(ctx, http.MethodPost, qrzComBaseURL, strings.NewReader(form.Encode()), map[string]string{
			"Content-Type": "application/x-www-form-urlencoded",
		})
		if err != nil {
			return authResult{}, fmt.Errorf("qrz.com auth: %w", err)
		}
		var doc qrzComResponse
		if err := decodeXML(body, &doc); err != nil {
			return authResult{}, fmt.Errorf("qrz.com auth decode: %w", err)
		}
		key := strings.TrimSpace(doc.Session.Key)
		if key == "" {
			msg := strings.TrimSpace(doc.Session.Error)
			if msg != "" && isAuthError(msg) {
				return authResult{}, newAuthError(sourceQRZCom, msg)
			}
			if msg == "" {
				msg = "empty session key"
			}
			return authResult{}, fmt.Errorf("qrz.com auth: %s", msg)
		}
		return authResult{
			key:      key,
			ttl:      sessionTTL,
			warnings: collectQRZSessionWarnings(doc.Session),
		}, nil
	}

	queryFn := func(ctx context.Context, key string) (Result, error) {
		endpoint := fmt.Sprintf("%s?s=%s;callsign=%s",
			qrzComBaseURL,
			url.QueryEscape(key),
			url.QueryEscape(call),
		)
		body, err := s.doRequest(ctx, http.MethodGet, endpoint, nil, nil)
		if err != nil {
			return Result{}, fmt.Errorf("qrz.com query: %w", err)
		}
		var doc qrzComResponse
		if err := decodeXML(body, &doc); err != nil {
			return Result{}, fmt.Errorf("qrz.com query decode: %w", err)
		}

		if errMsg := strings.TrimSpace(doc.Session.Error); errMsg != "" {
			if isSessionError(errMsg) {
				return Result{}, errSessionExpired
			}
			if isNotFoundError(errMsg) {
				return Result{}, ErrNotFound
			}
			if isAuthError(errMsg) {
				return Result{}, newAuthError(sourceQRZCom, errMsg)
			}
			return Result{}, fmt.Errorf("qrz.com error: %s", errMsg)
		}
		if strings.TrimSpace(doc.Session.Key) == "" {
			return Result{}, errSessionExpired
		}

		c := doc.Callsign
		resolvedCall := strings.TrimSpace(c.Call)
		if resolvedCall == "" {
			return Result{}, ErrNotFound
		}

		name := joinName(c.FName, c.Name)
		if name == "" {
			name = firstNonEmpty(c.NameFmt, c.Nickname)
		}

		return Result{
			Callsign: strings.ToUpper(resolvedCall),
			Name:     name,
			QTH:      strings.TrimSpace(c.Addr2),
			Grid:     sanitizeGrid(c.Grid),
			State:    strings.TrimSpace(c.State),
			County:   strings.TrimSpace(c.County),
			Country:  firstNonEmpty(c.Land, c.Country),
			DXCC:     parseInt(c.DXCC),
			CQZone:   parseInt(c.CQZone),
			ITUZone:  parseInt(c.ITUZone),
			IOTA:     strings.TrimSpace(c.IOTA),
			Lat:      parseFloatPtr(c.Lat),
			Lon:      parseFloatPtr(c.Lon),
			Email:    strings.TrimSpace(c.Email),
			QSLInfo:  strings.TrimSpace(c.QSLMgr),
			ImageURL: strings.TrimSpace(c.Image),
			Source:   sourceQRZCom,
			Warnings: collectQRZSessionWarnings(doc.Session),
		}, nil
	}

	return s.withSessionRetry(ctx, providerQRZCom, username, authFn, queryFn)
}

// --- QRZ.ru XML API ---
// Per https://m.qrz.ru/help/api/xml:
//   - Login returns <Session><session_id>...</session_id> or <session><errorcode>403</errorcode><error>...</error></session>.
//   - Callsign query uses id=<session_id>&callsign=<callsign>.

type qrzRuResponse struct {
	XMLName      xml.Name      `xml:"QRZDatabase"`
	Session      qrzRuSession  `xml:"Session"`
	LowerSession qrzRuSession  `xml:"session"`
	Callsign     qrzRuCallsign `xml:"Callsign"`
}

type qrzRuSession struct {
	SessionID string `xml:"session_id"`
	Key       string `xml:"Key"`
	ErrorCode string `xml:"errorcode"`
	Error     string `xml:"Error"`
	LowerErr  string `xml:"error"`
}

func (r qrzRuResponse) sessionKey() string {
	return firstNonEmpty(r.Session.SessionID, r.LowerSession.SessionID, r.Session.Key, r.LowerSession.Key)
}

func (r qrzRuResponse) sessionError() string {
	return firstNonEmpty(r.Session.Error, r.Session.LowerErr, r.LowerSession.Error, r.LowerSession.LowerErr)
}

func (r qrzRuResponse) sessionErrorCode() string {
	return firstNonEmpty(r.Session.ErrorCode, r.LowerSession.ErrorCode)
}

type qrzRuCallsign struct {
	Call     string `xml:"call"`
	EName    string `xml:"ename"`
	ESurname string `xml:"esurname"`
	FName    string `xml:"fname"`
	Name     string `xml:"name"`
	Surname  string `xml:"surname"`
	QTH      string `xml:"qth"`
	City     string `xml:"city"`
	State    string `xml:"state"`
	County   string `xml:"county"`
	Country  string `xml:"country"`
	DXCC     string `xml:"dxcc"`
	Grid     string `xml:"grid"`
	Locator  string `xml:"locator"`
	CQZone   string `xml:"cqzone"`
	ITUZone  string `xml:"ituzone"`
	Email    string `xml:"email"`
	QSLVia   string `xml:"qslvia"`
	QSLMgr   string `xml:"qslmgr"`
	Image    string `xml:"image"`
	Foto     string `xml:"foto"`
}

func (s *Service) lookupQRZRu(ctx context.Context, username, password, call string) (Result, error) {
	authFn := func(ctx context.Context) (authResult, error) {
		form := url.Values{}
		form.Set("u", username)
		form.Set("p", password)
		form.Set("agent", s.agentString())

		body, err := s.doRequest(ctx, http.MethodPost, qrzRuLoginURL, strings.NewReader(form.Encode()), map[string]string{
			"Content-Type": "application/x-www-form-urlencoded",
		})
		if err != nil {
			var statusErr *httpStatusError
			if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusForbidden {
				var doc qrzRuResponse
				_ = decodeXML(statusErr.Body, &doc)
				return authResult{}, newAuthError(sourceQRZRu, firstNonEmpty(doc.sessionError(), "access denied (HTTP 403)"))
			}
			return authResult{}, fmt.Errorf("qrz.ru auth: %w", err)
		}
		var doc qrzRuResponse
		if err := decodeXML(body, &doc); err != nil {
			return authResult{}, fmt.Errorf("qrz.ru auth decode: %w", err)
		}
		key := doc.sessionKey()
		if key == "" {
			msg := doc.sessionError()
			code := doc.sessionErrorCode()
			if code == "403" || (msg != "" && isAuthError(msg)) {
				return authResult{}, newAuthError(sourceQRZRu, firstNonEmpty(msg, "access denied"))
			}
			if msg == "" {
				msg = "empty session key"
			}
			return authResult{}, fmt.Errorf("qrz.ru auth: %s", msg)
		}
		return authResult{key: key, ttl: sessionTTL}, nil
	}

	queryFn := func(ctx context.Context, key string) (Result, error) {
		params := url.Values{}
		params.Set("id", key)
		params.Set("callsign", call)
		endpoint := qrzRuCallURL + "?" + params.Encode()

		body, err := s.doRequest(ctx, http.MethodGet, endpoint, nil, nil)
		if err != nil {
			var statusErr *httpStatusError
			if errors.As(err, &statusErr) {
				switch statusErr.StatusCode {
				case http.StatusForbidden:
					var doc qrzRuResponse
					_ = decodeXML(statusErr.Body, &doc)
					if isSessionError(doc.sessionError()) {
						return Result{}, errSessionExpired
					}
					return Result{}, newAuthError(sourceQRZRu, firstNonEmpty(doc.sessionError(), "access denied (HTTP 403)"))
				case http.StatusNotFound:
					return Result{}, ErrNotFound
				}
			}
			return Result{}, fmt.Errorf("qrz.ru query: %w", err)
		}
		var doc qrzRuResponse
		if err := decodeXML(body, &doc); err != nil {
			return Result{}, fmt.Errorf("qrz.ru query decode: %w", err)
		}

		if errMsg := doc.sessionError(); errMsg != "" {
			if isSessionError(errMsg) {
				return Result{}, errSessionExpired
			}
			if doc.sessionErrorCode() == "404" || isNotFoundError(errMsg) {
				return Result{}, ErrNotFound
			}
			if doc.sessionErrorCode() == "403" || isAuthError(errMsg) {
				return Result{}, newAuthError(sourceQRZRu, errMsg)
			}
			return Result{}, fmt.Errorf("qrz.ru error: %s", errMsg)
		}

		c := doc.Callsign
		resolvedCall := strings.TrimSpace(c.Call)
		if resolvedCall == "" {
			return Result{}, ErrNotFound
		}

		name := joinName(c.EName, c.ESurname)
		if name == "" {
			name = joinName(firstNonEmpty(c.FName, c.Name), c.Surname)
		}

		return Result{
			Callsign: strings.ToUpper(resolvedCall),
			Name:     name,
			QTH:      firstNonEmpty(c.QTH, c.City),
			Grid:     sanitizeGrid(firstNonEmpty(c.Grid, c.Locator)),
			State:    strings.TrimSpace(c.State),
			County:   strings.TrimSpace(c.County),
			Country:  strings.TrimSpace(c.Country),
			DXCC:     parseInt(c.DXCC),
			CQZone:   parseInt(c.CQZone),
			ITUZone:  parseInt(c.ITUZone),
			Email:    strings.TrimSpace(c.Email),
			QSLInfo:  firstNonEmpty(c.QSLVia, c.QSLMgr),
			ImageURL: firstNonEmpty(c.Image, c.Foto),
			Source:   sourceQRZRu,
		}, nil
	}

	return s.withSessionRetry(ctx, providerQRZRu, username, authFn, queryFn)
}

// --- HamQTH API v2 ---
// Per https://www.hamqth.com/developers:
//   - Direct API key: Authorization: Bearer hqk_... (no /api/v2/login needed)
//   - Session login: POST /api/v2/login with JSON {"callsign": "...", "password": "..."}
//   - Callbook lookup: GET /api/v2/callbook/{callsign}?app=<agent>

type hamQTHV2LoginRequest struct {
	Callsign string `json:"callsign"`
	Password string `json:"password"`
}

type hamQTHV2LoginResponse struct {
	Token     string `json:"token"`
	ExpiresIn int    `json:"expiresIn"`
}

type hamQTHV2QSL struct {
	Via    string `json:"via"`
	Bureau *bool  `json:"bureau"`
	Direct *bool  `json:"direct"`
	LoTW   *bool  `json:"lotw"`
	EQSL   *bool  `json:"eqsl"`
}

type hamQTHV2CallbookResponse struct {
	Callsign string `json:"callsign"`
	Nick     string `json:"nick"`
	Name     string `json:"name"`
	QTH      string `json:"qth"`
	DXCC     int    `json:"dxcc"`
	Country  string `json:"country"`
	CQ       int    `json:"cq"`
	ITU      int    `json:"itu"`
	Location *struct {
		Lat  *float64 `json:"lat"`
		Lon  *float64 `json:"lon"`
		Grid string   `json:"grid"`
	} `json:"location"`
	Address *struct {
		Name    string `json:"name"`
		City    string `json:"city"`
		Country string `json:"country"`
	} `json:"address"`
	Region *struct {
		USState  string `json:"usState"`
		USCounty string `json:"usCounty"`
		DOK      string `json:"dok"`
	} `json:"region"`
	IOTA    string       `json:"iota"`
	QSL     *hamQTHV2QSL `json:"qsl"`
	Email   string       `json:"email"`
	Picture string       `json:"picture"`
}

type problemDetails struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

func extractProblemDetail(body []byte) string {
	var p problemDetails
	if err := json.Unmarshal(body, &p); err != nil {
		return ""
	}
	return firstNonEmpty(p.Detail, p.Title)
}

func formatRateLimitWarning(provider string, retryAfter time.Duration, detail string) string {
	if retryAfter > 0 {
		secs := int(retryAfter.Round(time.Second).Seconds())
		if secs < 1 {
			secs = 1
		}
		if detail != "" {
			return fmt.Sprintf("%s rate limited (%s). Retry after %ds.", provider, detail, secs)
		}
		return fmt.Sprintf("%s rate limited. Retry after %ds.", provider, secs)
	}
	if detail != "" {
		return fmt.Sprintf("%s rate limited (%s). Try again shortly.", provider, detail)
	}
	return fmt.Sprintf("%s rate limited. Try again shortly.", provider)
}

func formatHamQTHQSL(qsl *hamQTHV2QSL) string {
	if qsl == nil {
		return ""
	}
	var parts []string
	if via := strings.TrimSpace(qsl.Via); via != "" {
		parts = append(parts, via)
	}
	if qsl.LoTW != nil && *qsl.LoTW {
		parts = append(parts, "LoTW")
	}
	if qsl.EQSL != nil && *qsl.EQSL {
		parts = append(parts, "eQSL")
	}
	if qsl.Bureau != nil && *qsl.Bureau {
		parts = append(parts, "Bureau")
	}
	if qsl.Direct != nil && *qsl.Direct {
		parts = append(parts, "Direct")
	}
	return strings.Join(parts, ", ")
}

func (s *Service) queryHamQTHV2(ctx context.Context, token, call string, isAPIKey bool) (Result, error) {
	params := url.Values{}
	params.Set("app", s.agentString())
	endpoint := fmt.Sprintf(hamQTHV2CallURLFmt, url.PathEscape(call)) + "?" + params.Encode()

	body, err := s.doRequest(ctx, http.MethodGet, endpoint, nil, map[string]string{
		"Authorization": "Bearer " + token,
		"Accept":        "application/json",
	})
	if err != nil {
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) {
			detail := extractProblemDetail(statusErr.Body)
			switch statusErr.StatusCode {
			case http.StatusUnauthorized:
				if isAPIKey {
					return Result{}, newAuthError(sourceHamQTH, firstNonEmpty(detail, "API key rejected or revoked"))
				}
				return Result{}, errSessionExpired
			case http.StatusNotFound:
				return Result{}, ErrNotFound
			case http.StatusTooManyRequests:
				delay := statusErr.RetryAfter
				if delay <= 0 {
					delay = hamQTHDefaultCooldown
				}
				until := time.Now().UTC().Add(delay)
				return Result{}, &transientWarningError{
					Message:      formatRateLimitWarning(sourceHamQTH, delay, detail),
					Err:          statusErr,
					BlockedUntil: &until,
				}
			default:
				if detail != "" {
					return Result{}, fmt.Errorf("hamqth query (HTTP %d): %s", statusErr.StatusCode, detail)
				}
			}
		}
		return Result{}, fmt.Errorf("hamqth query: %w", err)
	}

	var doc hamQTHV2CallbookResponse
	if err := json.Unmarshal(body, &doc); err != nil {
		return Result{}, fmt.Errorf("hamqth query decode: %w", err)
	}

	resolvedCall := strings.TrimSpace(doc.Callsign)
	if resolvedCall == "" {
		return Result{}, ErrNotFound
	}

	var (
		addrName    string
		addrCity    string
		addrCountry string
		grid        string
		lat         *float64
		lon         *float64
		usState     string
		usCounty    string
		dok         string
	)
	if doc.Address != nil {
		addrName = doc.Address.Name
		addrCity = doc.Address.City
		addrCountry = doc.Address.Country
	}
	if doc.Location != nil {
		grid = sanitizeGrid(doc.Location.Grid)
		lat = doc.Location.Lat
		lon = doc.Location.Lon
	}
	if doc.Region != nil {
		usState = strings.TrimSpace(doc.Region.USState)
		usCounty = strings.TrimSpace(doc.Region.USCounty)
		dok = strings.TrimSpace(doc.Region.DOK)
	}

	return Result{
		Callsign: strings.ToUpper(resolvedCall),
		Name:     firstNonEmpty(doc.Name, addrName, doc.Nick),
		QTH:      firstNonEmpty(doc.QTH, addrCity),
		Grid:     grid,
		State:    usState,
		County:   usCounty,
		Country:  firstNonEmpty(doc.Country, addrCountry),
		DXCC:     doc.DXCC,
		CQZone:   doc.CQ,
		ITUZone:  doc.ITU,
		IOTA:     strings.TrimSpace(doc.IOTA),
		DOK:      dok,
		Lat:      lat,
		Lon:      lon,
		Email:    strings.TrimSpace(doc.Email),
		QSLInfo:  formatHamQTHQSL(doc.QSL),
		ImageURL: strings.TrimSpace(doc.Picture),
		Source:   sourceHamQTH,
	}, nil
}

func (s *Service) lookupHamQTH(ctx context.Context, username, secret, call string) (Result, error) {
	if isHamQTHAPIKey(secret) {
		return s.queryHamQTHV2(ctx, strings.TrimSpace(secret), call, true)
	}

	authFn := func(ctx context.Context) (authResult, error) {
		payload, err := json.Marshal(hamQTHV2LoginRequest{
			Callsign: strings.TrimSpace(username),
			Password: secret,
		})
		if err != nil {
			return authResult{}, fmt.Errorf("hamqth auth encode: %w", err)
		}

		body, err := s.doRequest(ctx, http.MethodPost, hamQTHV2LoginURL, bytes.NewReader(payload), map[string]string{
			"Content-Type": "application/json",
			"Accept":       "application/json",
		})
		if err != nil {
			var statusErr *httpStatusError
			if errors.As(err, &statusErr) {
				detail := extractProblemDetail(statusErr.Body)
				switch statusErr.StatusCode {
				case http.StatusUnauthorized:
					return authResult{}, newAuthError(sourceHamQTH, firstNonEmpty(detail, "invalid username or password"))
				case http.StatusTooManyRequests:
					delay := statusErr.RetryAfter
					if delay <= 0 {
						delay = hamQTHDefaultCooldown
					}
					until := time.Now().UTC().Add(delay)
					return authResult{}, &transientWarningError{
						Message:      formatRateLimitWarning(sourceHamQTH, delay, detail),
						Err:          statusErr,
						BlockedUntil: &until,
					}
				default:
					if detail != "" {
						return authResult{}, fmt.Errorf("hamqth auth (HTTP %d): %s", statusErr.StatusCode, detail)
					}
				}
			}
			return authResult{}, fmt.Errorf("hamqth auth: %w", err)
		}

		var doc hamQTHV2LoginResponse
		if err := json.Unmarshal(body, &doc); err != nil {
			return authResult{}, fmt.Errorf("hamqth auth decode: %w", err)
		}
		token := strings.TrimSpace(doc.Token)
		if token == "" {
			return authResult{}, errors.New("hamqth auth: empty token")
		}

		ttl := sessionTTL
		if doc.ExpiresIn > 0 {
			d := time.Duration(doc.ExpiresIn) * time.Second
			if d > hamQTHSafetyMargin {
				d -= hamQTHSafetyMargin
			}
			if d < ttl {
				ttl = d
			}
		}
		return authResult{key: token, ttl: ttl}, nil
	}

	queryFn := func(ctx context.Context, token string) (Result, error) {
		return s.queryHamQTHV2(ctx, token, call, false)
	}

	return s.withSessionRetry(ctx, providerHamQTH, username, authFn, queryFn)
}

// --- Callook.info JSON API ---

type callookResponse struct {
	Status  string `json:"status"`
	Name    string `json:"name"`
	Current struct {
		Callsign string `json:"callsign"`
	} `json:"current"`
	Address struct {
		Line1 string `json:"line1"`
		Line2 string `json:"line2"`
	} `json:"address"`
	Location struct {
		Latitude   json.RawMessage `json:"latitude"`
		Longitude  json.RawMessage `json:"longitude"`
		Gridsquare string          `json:"gridsquare"`
	} `json:"location"`
}

func isUSFCCTerritoryDXCC(adif int) bool {
	switch adif {
	case 291, // United States
		6,   // Alaska
		9,   // American Samoa
		20,  // Baker & Howland Islands
		43,  // Desecheo Island
		103, // Guam
		105, // Guantanamo Bay
		110, // Hawaii
		123, // Johnston Island
		138, // Kure Island
		166, // Mariana Islands
		174, // Midway Island
		182, // Navassa Island
		197, // Palmyra & Jarvis Islands
		202, // Puerto Rico
		285, // US Virgin Islands
		297, // Wake Island
		515: // Swains Island
		return true
	default:
		return false
	}
}

func (s *Service) lookupCallook(ctx context.Context, call string) (Result, error) {
	if s.refdata == nil {
		return Result{}, errCallookSkipped
	}
	entity, ok := s.refdata.LookupDXCC(ctx, call, time.Now().UTC())
	if !ok || !isUSFCCTerritoryDXCC(entity.ADIF) {
		return Result{}, errCallookSkipped
	}

	endpoint := fmt.Sprintf(callookURLFmt, url.PathEscape(call))
	body, err := s.doRequest(ctx, http.MethodGet, endpoint, nil, nil)
	if err != nil {
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusNotFound {
			return Result{}, ErrNotFound
		}
		return Result{}, fmt.Errorf("callook.info query: %w", err)
	}

	var doc callookResponse
	if err := json.Unmarshal(body, &doc); err != nil {
		return Result{}, fmt.Errorf("callook.info decode: %w", err)
	}
	status := strings.ToUpper(strings.TrimSpace(doc.Status))
	if status == "UPDATING" {
		return Result{}, &transientWarningError{
			Message: "Callook.info database is currently updating; try again shortly.",
		}
	}
	if status != "VALID" {
		return Result{}, ErrNotFound
	}

	resolvedCall := strings.ToUpper(strings.TrimSpace(doc.Current.Callsign))
	if resolvedCall == "" {
		resolvedCall = call
	}

	country := strings.TrimSpace(entity.Name)
	if country == "" {
		country = "United States"
	}
	dxcc := entity.ADIF
	if dxcc == 0 {
		dxcc = 291
	}

	qth, state := parseCallookCityState(doc.Address.Line2)
	return Result{
		Callsign: resolvedCall,
		Name:     strings.TrimSpace(doc.Name),
		QTH:      qth,
		Grid:     sanitizeGrid(doc.Location.Gridsquare),
		State:    state,
		Country:  country,
		DXCC:     dxcc,
		Lat:      parseJSONFloatPtr(doc.Location.Latitude),
		Lon:      parseJSONFloatPtr(doc.Location.Longitude),
		Source:   sourceCallook,
	}, nil
}

func sanitizeGrid(raw string) string {
	g := strings.TrimSpace(raw)
	if g == "" || strings.EqualFold(g, "unknown") {
		return ""
	}
	upper := strings.ToUpper(g)
	if upper == "AA00" || upper == "AA00AA" {
		return ""
	}
	return g
}

// parseCallookCityState extracts city and 2-letter US state from Callook's
// address.line2 field (formatted as "CITY, ST 12345").
func parseCallookCityState(line2 string) (city, state string) {
	line2 = strings.TrimSpace(line2)
	if line2 == "" {
		return "", ""
	}
	idx := strings.LastIndex(line2, ",")
	if idx < 0 {
		return line2, ""
	}
	city = strings.TrimSpace(line2[:idx])
	fields := strings.Fields(line2[idx+1:])
	if len(fields) > 0 && len(fields[0]) == 2 {
		state = strings.ToUpper(fields[0])
	}
	return city, state
}

func isSessionError(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "session") ||
		strings.Contains(lower, "expired") ||
		strings.Contains(lower, "timeout")
}

func isNotFoundError(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "not found") ||
		strings.Contains(lower, "no callsign")
}

func isAuthError(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "username") ||
		strings.Contains(lower, "password") ||
		strings.Contains(lower, "incorrect") ||
		strings.Contains(lower, "wrong user") ||
		strings.Contains(lower, "non-subscriber") ||
		strings.Contains(lower, "subscription") ||
		strings.Contains(lower, "blocked") ||
		strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "access denied") ||
		strings.Contains(lower, "disabled") ||
		strings.Contains(lower, "invalid api") ||
		strings.Contains(lower, "banned")
}

func joinName(first, last string) string {
	first = strings.TrimSpace(first)
	last = strings.TrimSpace(last)
	switch {
	case first != "" && last != "":
		return first + " " + last
	case first != "":
		return first
	default:
		return last
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func parseInt(raw string) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0
	}
	return v
}

func parseFloatPtr(raw string) *float64 {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "unknown") {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}

func parseJSONFloatPtr(raw json.RawMessage) *float64 {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return nil
		}
		return parseFloatPtr(str)
	}
	return parseFloatPtr(s)
}
