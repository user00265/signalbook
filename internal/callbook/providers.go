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

	"github.com/user00265/signalbook/internal/radio"
)

const (
	qrzComBaseURL = "https://xmldata.qrz.com/xml/current/"
	qrzRuLoginURL = "https://api.qrz.ru/login"
	qrzRuCallURL  = "https://api.qrz.ru/callsign"
	hamQTHBaseURL = "https://www.hamqth.com/xml.php"
	callookURLFmt = "https://callook.info/%s/json"

	agentName        = "signalbook"
	maxResponseBytes = 1 << 20 // 1 MiB
)

var (
	errSessionExpired = errors.New("callbook: session expired")
	blockedUntilRe    = regexp.MustCompile(`(?i)blocked\s+until\s+(\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2})\s*UTC`)
)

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

func (s *Service) fetchBody(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return body, nil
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

func (s *Service) withSessionRetry(
	ctx context.Context,
	provider, username string,
	authFn func(context.Context) (string, error),
	queryFn func(context.Context, string) (Result, error),
) (Result, error) {
	key, ok := s.getSession(provider, username)
	if !ok {
		var err error
		key, err = authFn(ctx)
		if err != nil {
			return Result{}, err
		}
		s.setSession(provider, username, key)
	}

	res, err := queryFn(ctx, key)
	if !errors.Is(err, errSessionExpired) {
		return res, err
	}

	s.clearSession(provider, username)
	key, err = authFn(ctx)
	if err != nil {
		return Result{}, err
	}
	s.setSession(provider, username, key)

	return queryFn(ctx, key)
}

// --- QRZ.com XML API ---

type qrzComResponse struct {
	XMLName  xml.Name       `xml:"QRZDatabase"`
	Session  qrzComSession  `xml:"Session"`
	Callsign qrzComCallsign `xml:"Callsign"`
}

type qrzComSession struct {
	Key   string `xml:"Key"`
	Error string `xml:"Error"`
}

type qrzComCallsign struct {
	Call    string `xml:"call"`
	FName   string `xml:"fname"`
	Name    string `xml:"name"`
	NameFmt string `xml:"name_fmt"`
	Addr2   string `xml:"addr2"`
	State   string `xml:"state"`
	Country string `xml:"country"`
	DXCC    string `xml:"dxcc"`
	Grid    string `xml:"grid"`
	County  string `xml:"county"`
	CQZone  string `xml:"cqzone"`
	ITUZone string `xml:"ituzone"`
	Email   string `xml:"email"`
	QSLMgr  string `xml:"qslmgr"`
	Image   string `xml:"image"`
}

func (s *Service) lookupQRZCom(ctx context.Context, username, password, call string) (Result, error) {
	authFn := func(ctx context.Context) (string, error) {
		endpoint := fmt.Sprintf("%s?username=%s;password=%s;agent=%s",
			qrzComBaseURL,
			url.QueryEscape(username),
			url.QueryEscape(password),
			agentName,
		)
		body, err := s.fetchBody(ctx, endpoint)
		if err != nil {
			return "", fmt.Errorf("qrz.com auth: %w", err)
		}
		var doc qrzComResponse
		if err := decodeXML(body, &doc); err != nil {
			return "", fmt.Errorf("qrz.com auth decode: %w", err)
		}
		key := strings.TrimSpace(doc.Session.Key)
		if key == "" {
			msg := strings.TrimSpace(doc.Session.Error)
			if msg == "" {
				msg = "empty session key"
			}
			return "", newAuthError(sourceQRZCom, msg)
		}
		return key, nil
	}

	queryFn := func(ctx context.Context, key string) (Result, error) {
		endpoint := fmt.Sprintf("%s?s=%s;callsign=%s",
			qrzComBaseURL,
			url.QueryEscape(key),
			url.QueryEscape(call),
		)
		body, err := s.fetchBody(ctx, endpoint)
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
		if strings.TrimSpace(doc.Session.Key) == "" && strings.TrimSpace(doc.Callsign.Call) == "" {
			return Result{}, errSessionExpired
		}

		c := doc.Callsign
		resolvedCall := strings.TrimSpace(c.Call)
		if resolvedCall == "" {
			return Result{}, ErrNotFound
		}

		name := joinName(c.FName, c.Name)
		if name == "" {
			name = strings.TrimSpace(c.NameFmt)
		}

		return Result{
			Callsign: strings.ToUpper(resolvedCall),
			Name:     name,
			QTH:      strings.TrimSpace(c.Addr2),
			Grid:     strings.TrimSpace(c.Grid),
			State:    strings.TrimSpace(c.State),
			County:   strings.TrimSpace(c.County),
			Country:  strings.TrimSpace(c.Country),
			DXCC:     parseInt(c.DXCC),
			CQZone:   parseInt(c.CQZone),
			ITUZone:  parseInt(c.ITUZone),
			Email:    strings.TrimSpace(c.Email),
			QSLInfo:  strings.TrimSpace(c.QSLMgr),
			ImageURL: strings.TrimSpace(c.Image),
			Source:   sourceQRZCom,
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
	Call    string `xml:"call"`
	FName   string `xml:"fname"`
	Name    string `xml:"name"`
	Surname string `xml:"surname"`
	QTH     string `xml:"qth"`
	City    string `xml:"city"`
	State   string `xml:"state"`
	County  string `xml:"county"`
	Country string `xml:"country"`
	DXCC    string `xml:"dxcc"`
	Grid    string `xml:"grid"`
	Locator string `xml:"locator"`
	CQZone  string `xml:"cqzone"`
	ITUZone string `xml:"ituzone"`
	Email   string `xml:"email"`
	QSLVia  string `xml:"qslvia"`
	QSLMgr  string `xml:"qslmgr"`
	Image   string `xml:"image"`
	Foto    string `xml:"foto"`
}

func (s *Service) lookupQRZRu(ctx context.Context, username, password, call string) (Result, error) {
	authFn := func(ctx context.Context) (string, error) {
		params := url.Values{}
		params.Set("u", username)
		params.Set("p", password)
		params.Set("agent", agentName)
		endpoint := qrzRuLoginURL + "?" + params.Encode()

		body, err := s.fetchBody(ctx, endpoint)
		if err != nil {
			return "", fmt.Errorf("qrz.ru auth: %w", err)
		}
		var doc qrzRuResponse
		if err := decodeXML(body, &doc); err != nil {
			return "", fmt.Errorf("qrz.ru auth decode: %w", err)
		}
		key := doc.sessionKey()
		if key == "" {
			msg := doc.sessionError()
			if msg == "" {
				msg = "empty session key"
			}
			return "", newAuthError(sourceQRZRu, msg)
		}
		return key, nil
	}

	queryFn := func(ctx context.Context, key string) (Result, error) {
		params := url.Values{}
		params.Set("id", key)
		params.Set("callsign", call)
		endpoint := qrzRuCallURL + "?" + params.Encode()

		body, err := s.fetchBody(ctx, endpoint)
		if err != nil {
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

		name := joinName(c.FName, firstNonEmpty(c.Surname, c.Name))
		if name == "" {
			name = strings.TrimSpace(c.Name)
		}

		return Result{
			Callsign: strings.ToUpper(resolvedCall),
			Name:     name,
			QTH:      firstNonEmpty(c.QTH, c.City),
			Grid:     firstNonEmpty(c.Grid, c.Locator),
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

// --- HamQTH XML API ---

type hamQTHResponse struct {
	XMLName xml.Name      `xml:"HamQTH"`
	Session hamQTHSession `xml:"session"`
	Search  hamQTHSearch  `xml:"search"`
}

type hamQTHSession struct {
	SessionID string `xml:"session_id"`
	Error     string `xml:"error"`
}

type hamQTHSearch struct {
	Callsign   string `xml:"callsign"`
	Nick       string `xml:"nick"`
	QTH        string `xml:"qth"`
	Country    string `xml:"country"`
	ADIF       string `xml:"adif"`
	ITU        string `xml:"itu"`
	CQ         string `xml:"cq"`
	Grid       string `xml:"grid"`
	AdrName    string `xml:"adr_name"`
	AdrCity    string `xml:"adr_city"`
	AdrCountry string `xml:"adr_country"`
	USState    string `xml:"us_state"`
	USCounty   string `xml:"us_county"`
	Email      string `xml:"email"`
	QSLVia     string `xml:"qsl_via"`
	Picture    string `xml:"picture"`
}

func (s *Service) lookupHamQTH(ctx context.Context, username, password, call string) (Result, error) {
	authFn := func(ctx context.Context) (string, error) {
		params := url.Values{}
		params.Set("u", username)
		params.Set("p", password)
		endpoint := hamQTHBaseURL + "?" + params.Encode()

		body, err := s.fetchBody(ctx, endpoint)
		if err != nil {
			return "", fmt.Errorf("hamqth auth: %w", err)
		}
		var doc hamQTHResponse
		if err := decodeXML(body, &doc); err != nil {
			return "", fmt.Errorf("hamqth auth decode: %w", err)
		}
		key := strings.TrimSpace(doc.Session.SessionID)
		if key == "" {
			msg := strings.TrimSpace(doc.Session.Error)
			if msg == "" {
				msg = "empty session id"
			}
			return "", newAuthError(sourceHamQTH, msg)
		}
		return key, nil
	}

	queryFn := func(ctx context.Context, key string) (Result, error) {
		params := url.Values{}
		params.Set("id", key)
		params.Set("callsign", call)
		params.Set("prg", agentName)
		endpoint := hamQTHBaseURL + "?" + params.Encode()

		body, err := s.fetchBody(ctx, endpoint)
		if err != nil {
			return Result{}, fmt.Errorf("hamqth query: %w", err)
		}
		var doc hamQTHResponse
		if err := decodeXML(body, &doc); err != nil {
			return Result{}, fmt.Errorf("hamqth query decode: %w", err)
		}

		if errMsg := strings.TrimSpace(doc.Session.Error); errMsg != "" {
			if isSessionError(errMsg) {
				return Result{}, errSessionExpired
			}
			if isNotFoundError(errMsg) {
				return Result{}, ErrNotFound
			}
			if isAuthError(errMsg) {
				return Result{}, newAuthError(sourceHamQTH, errMsg)
			}
			return Result{}, fmt.Errorf("hamqth error: %s", errMsg)
		}

		c := doc.Search
		resolvedCall := strings.TrimSpace(c.Callsign)
		if resolvedCall == "" {
			return Result{}, ErrNotFound
		}

		return Result{
			Callsign: strings.ToUpper(resolvedCall),
			Name:     firstNonEmpty(c.AdrName, c.Nick),
			QTH:      firstNonEmpty(c.QTH, c.AdrCity),
			Grid:     strings.TrimSpace(c.Grid),
			State:    strings.TrimSpace(c.USState),
			County:   strings.TrimSpace(c.USCounty),
			Country:  firstNonEmpty(c.Country, c.AdrCountry),
			DXCC:     parseInt(c.ADIF),
			CQZone:   parseInt(c.CQ),
			ITUZone:  parseInt(c.ITU),
			Email:    strings.TrimSpace(c.Email),
			QSLInfo:  strings.TrimSpace(c.QSLVia),
			ImageURL: strings.TrimSpace(c.Picture),
			Source:   sourceHamQTH,
		}, nil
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
		Gridsquare string `json:"gridsquare"`
	} `json:"location"`
}

func (s *Service) lookupCallook(ctx context.Context, call string) (Result, error) {
	endpoint := fmt.Sprintf(callookURLFmt, url.PathEscape(call))
	body, err := s.fetchBody(ctx, endpoint)
	if err != nil {
		return Result{}, fmt.Errorf("callook.info query: %w", err)
	}

	var doc callookResponse
	if err := json.Unmarshal(body, &doc); err != nil {
		return Result{}, fmt.Errorf("callook.info decode: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(doc.Status), "VALID") {
		return Result{}, ErrNotFound
	}

	resolvedCall := strings.ToUpper(strings.TrimSpace(doc.Current.Callsign))
	if resolvedCall == "" {
		resolvedCall = call
	}

	qth, state := parseCallookCityState(doc.Address.Line2)
	res := Result{
		Callsign: resolvedCall,
		Name:     strings.TrimSpace(doc.Name),
		QTH:      qth,
		Grid:     strings.TrimSpace(doc.Location.Gridsquare),
		State:    state,
		Country:  "United States",
		Source:   sourceCallook,
	}

	if entity, ok := radio.LookupDXCC(resolvedCall); ok && entity.ADIF > 0 {
		res.DXCC = entity.ADIF
		res.Country = entity.Name
		res.CQZone = entity.CQZone
		res.ITUZone = entity.ITUZone
	}

	return res, nil
}

// parseCallookCityState extracts city and 2-letter US state from Callook's
// address.line2 field (formatted as "CITY, ST 12345").
func parseCallookCityState(line2 string) (city, state string) {
	line2 = strings.TrimSpace(line2)
	if line2 == "" {
		return "", ""
	}
	left, right, ok := strings.Cut(line2, ",")
	if !ok {
		return line2, ""
	}
	city = strings.TrimSpace(left)
	fields := strings.Fields(right)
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
