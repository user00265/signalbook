package blobstore

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	s3ServiceName    = "s3"
	s3MetaExpiresAt  = "X-Amz-Meta-Expires-At"
	s3EmptyBodyHash  = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	s3ErrBodyLimit   = 4096
	s3DefaultRegion  = "us-east-1"
	s3DefaultContent = "application/octet-stream"
)

// S3Config configures an S3-compatible object store (AWS S3, Garage, Backblaze B2).
type S3Config struct {
	Endpoint        string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	Prefix          string
	ForcePathStyle  bool
}

// S3Store implements Store against an S3-compatible HTTP API using AWS Signature Version 4.
type S3Store struct {
	cfg        S3Config
	baseURL    *url.URL
	httpClient *http.Client
}

var _ Store = (*S3Store)(nil)

type listObjectsV2Response struct {
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
	Contents              []struct {
		Key string `xml:"Key"`
	} `xml:"Contents"`
}

// NewS3 creates an S3-compatible blob store using the provided shared HTTP client.
func NewS3(cfg S3Config, httpClient *http.Client) (*S3Store, error) {
	if httpClient == nil {
		return nil, errors.New("blobstore: httpClient is required")
	}

	cfg.Bucket = strings.TrimSpace(cfg.Bucket)
	if cfg.Bucket == "" {
		return nil, errors.New("blobstore: s3 bucket is required")
	}

	cfg.Region = strings.TrimSpace(cfg.Region)
	if cfg.Region == "" {
		cfg.Region = s3DefaultRegion
	}

	cfg.AccessKeyID = strings.TrimSpace(cfg.AccessKeyID)
	if cfg.AccessKeyID == "" {
		return nil, errors.New("blobstore: s3 access key ID is required")
	}

	cfg.SecretAccessKey = strings.TrimSpace(cfg.SecretAccessKey)
	if cfg.SecretAccessKey == "" {
		return nil, errors.New("blobstore: s3 secret access key is required")
	}

	cfg.Prefix = strings.Trim(strings.TrimSpace(cfg.Prefix), "/")

	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://s3.%s.amazonaws.com", cfg.Region)
	} else if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}

	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("blobstore: parse s3 endpoint: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("blobstore: invalid s3 endpoint %q", cfg.Endpoint)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return &S3Store{
		cfg:        cfg,
		baseURL:    parsed,
		httpClient: httpClient,
	}, nil
}

// Put uploads an object to S3 with optional Content-Type and expiration metadata.
func (s *S3Store) Put(ctx context.Context, ns Namespace, key string, r io.Reader, opts PutOptions) (ObjectMeta, error) {
	if err := validateTarget(ns, key); err != nil {
		return ObjectMeta{}, err
	}
	if r == nil {
		return ObjectMeta{}, errors.New("blobstore: nil reader")
	}

	data, err := io.ReadAll(r)
	if err != nil {
		return ObjectMeta{}, fmt.Errorf("blobstore: read object: %w", err)
	}

	objKey := s.objectKey(ns, key)
	targetURL, canonicalURI := s.buildURL(objKey, nil)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL.String(), bytes.NewReader(data))
	if err != nil {
		return ObjectMeta{}, fmt.Errorf("blobstore: build put request: %w", err)
	}
	req.URL = targetURL
	req.Host = targetURL.Host
	req.ContentLength = int64(len(data))

	contentType := opts.ContentType
	if contentType == "" {
		contentType = s3DefaultContent
	}
	req.Header.Set("Content-Type", contentType)

	expiresAt := cloneTimeUTC(opts.ExpiresAt)
	if expiresAt != nil {
		req.Header.Set(s3MetaExpiresAt, expiresAt.Format(time.RFC3339Nano))
	}

	now := time.Now().UTC()
	sum := sha256.Sum256(data)
	s.signRequest(req, canonicalURI, "", hex.EncodeToString(sum[:]), now)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return ObjectMeta{}, fmt.Errorf("blobstore: s3 put: %w", err)
	}
	defer drainAndClose(resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ObjectMeta{}, s3StatusError("put", resp)
	}

	return ObjectMeta{
		Namespace:   ns,
		Key:         key,
		ContentType: opts.ContentType,
		Size:        int64(len(data)),
		ExpiresAt:   cloneTimeUTC(expiresAt),
		CreatedAt:   now,
	}, nil
}

// Get fetches an object's payload stream and metadata from S3.
func (s *S3Store) Get(ctx context.Context, ns Namespace, key string) (io.ReadCloser, ObjectMeta, error) {
	if err := validateTarget(ns, key); err != nil {
		return nil, ObjectMeta{}, err
	}

	objKey := s.objectKey(ns, key)
	targetURL, canonicalURI := s.buildURL(objKey, nil)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL.String(), http.NoBody)
	if err != nil {
		return nil, ObjectMeta{}, fmt.Errorf("blobstore: build get request: %w", err)
	}
	req.URL = targetURL
	req.Host = targetURL.Host
	s.signRequest(req, canonicalURI, "", s3EmptyBodyHash, time.Now().UTC())

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, ObjectMeta{}, fmt.Errorf("blobstore: s3 get: %w", err)
	}

	if resp.StatusCode == http.StatusNotFound {
		drainAndClose(resp.Body)
		return nil, ObjectMeta{}, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := s3StatusError("get", resp)
		drainAndClose(resp.Body)
		return nil, ObjectMeta{}, err
	}

	meta := metaFromS3Headers(ns, key, resp.Header, resp.ContentLength)
	return resp.Body, meta, nil
}

// Stat retrieves an object's metadata via S3 HeadObject without transferring its payload.
func (s *S3Store) Stat(ctx context.Context, ns Namespace, key string) (ObjectMeta, error) {
	if err := validateTarget(ns, key); err != nil {
		return ObjectMeta{}, err
	}

	objKey := s.objectKey(ns, key)
	targetURL, canonicalURI := s.buildURL(objKey, nil)

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, targetURL.String(), http.NoBody)
	if err != nil {
		return ObjectMeta{}, fmt.Errorf("blobstore: build head request: %w", err)
	}
	req.URL = targetURL
	req.Host = targetURL.Host
	s.signRequest(req, canonicalURI, "", s3EmptyBodyHash, time.Now().UTC())

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return ObjectMeta{}, fmt.Errorf("blobstore: s3 head: %w", err)
	}
	defer drainAndClose(resp.Body)

	if resp.StatusCode == http.StatusNotFound {
		return ObjectMeta{}, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ObjectMeta{}, s3StatusError("head", resp)
	}

	return metaFromS3Headers(ns, key, resp.Header, resp.ContentLength), nil
}

// Delete removes an object from S3.
func (s *S3Store) Delete(ctx context.Context, ns Namespace, key string) error {
	if err := validateTarget(ns, key); err != nil {
		return err
	}

	objKey := s.objectKey(ns, key)
	targetURL, canonicalURI := s.buildURL(objKey, nil)

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, targetURL.String(), http.NoBody)
	if err != nil {
		return fmt.Errorf("blobstore: build delete request: %w", err)
	}
	req.URL = targetURL
	req.Host = targetURL.Host
	s.signRequest(req, canonicalURI, "", s3EmptyBodyHash, time.Now().UTC())

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("blobstore: s3 delete: %w", err)
	}
	defer drainAndClose(resp.Body)

	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return s3StatusError("delete", resp)
	}
	return nil
}

// PruneExpired lists objects across all namespaces via ListObjectsV2 and deletes any whose
// x-amz-meta-expires-at timestamp is at or before now.
func (s *S3Store) PruneExpired(ctx context.Context, now time.Time) (int64, error) {
	cutoff := now.UTC()
	var pruned int64

	for _, ns := range []Namespace{NamespaceUploads, NamespaceExports} {
		nsPrefix := s.namespacePrefix(ns)
		continuationToken := ""

		for {
			if err := ctx.Err(); err != nil {
				return pruned, err
			}

			page, err := s.listObjectsV2(ctx, nsPrefix, continuationToken)
			if err != nil {
				return pruned, err
			}

			for _, item := range page.Contents {
				if err := ctx.Err(); err != nil {
					return pruned, err
				}
				key := strings.TrimPrefix(item.Key, nsPrefix)
				if key == "" || validateTarget(ns, key) != nil {
					continue
				}

				meta, err := s.Stat(ctx, ns, key)
				if err != nil {
					if errors.Is(err, ErrNotFound) {
						continue
					}
					return pruned, err
				}
				if meta.ExpiresAt == nil || meta.ExpiresAt.After(cutoff) {
					continue
				}

				if err := s.Delete(ctx, ns, key); err != nil {
					if errors.Is(err, ErrNotFound) {
						continue
					}
					return pruned, err
				}
				pruned++
			}

			if !page.IsTruncated || page.NextContinuationToken == "" {
				break
			}
			continuationToken = page.NextContinuationToken
		}
	}

	return pruned, nil
}

func (s *S3Store) listObjectsV2(ctx context.Context, prefix, continuationToken string) (listObjectsV2Response, error) {
	query := url.Values{}
	query.Set("list-type", "2")
	if prefix != "" {
		query.Set("prefix", prefix)
	}
	if continuationToken != "" {
		query.Set("continuation-token", continuationToken)
	}

	targetURL, canonicalURI := s.buildURL("", query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL.String(), http.NoBody)
	if err != nil {
		return listObjectsV2Response{}, fmt.Errorf("blobstore: build list request: %w", err)
	}
	req.URL = targetURL
	req.Host = targetURL.Host
	s.signRequest(req, canonicalURI, targetURL.RawQuery, s3EmptyBodyHash, time.Now().UTC())

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return listObjectsV2Response{}, fmt.Errorf("blobstore: s3 list: %w", err)
	}
	defer drainAndClose(resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return listObjectsV2Response{}, s3StatusError("list", resp)
	}

	var out listObjectsV2Response
	if err := xml.NewDecoder(resp.Body).Decode(&out); err != nil {
		return listObjectsV2Response{}, fmt.Errorf("blobstore: decode s3 list response: %w", err)
	}
	return out, nil
}

func (s *S3Store) namespacePrefix(ns Namespace) string {
	if s.cfg.Prefix != "" {
		return s.cfg.Prefix + "/" + string(ns) + "/"
	}
	return string(ns) + "/"
}

func (s *S3Store) objectKey(ns Namespace, key string) string {
	return s.namespacePrefix(ns) + key
}

func (s *S3Store) buildURL(objKey string, query url.Values) (*url.URL, string) {
	u := *s.baseURL
	basePath := strings.TrimRight(s.baseURL.Path, "/")
	encodedBase := ""
	if basePath != "" {
		encodedBase = sigV4Encode(basePath, false)
	}

	var rawPath, decodedPath string
	if s.cfg.ForcePathStyle {
		decodedPath = basePath + "/" + s.cfg.Bucket
		rawPath = encodedBase + "/" + sigV4Encode(s.cfg.Bucket, true)
		if objKey != "" {
			decodedPath += "/" + objKey
			rawPath += "/" + sigV4Encode(objKey, false)
		}
	} else {
		u.Host = s.cfg.Bucket + "." + s.baseURL.Host
		decodedPath = basePath + "/" + objKey
		rawPath = encodedBase + "/" + sigV4Encode(objKey, false)
	}

	u.Path = decodedPath
	u.RawPath = rawPath
	if len(query) > 0 {
		u.RawQuery = canonicalQueryString(query)
	} else {
		u.RawQuery = ""
	}
	return &u, rawPath
}

func (s *S3Store) signRequest(req *http.Request, canonicalURI, canonicalQuery, payloadHash string, now time.Time) {
	amzDate := now.UTC().Format("20060102T150405Z")
	dateStamp := now.UTC().Format("20060102")

	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}

	headers := make(map[string]string, len(req.Header)+1)
	headers["host"] = strings.TrimSpace(host)
	for k, vals := range req.Header {
		lk := strings.ToLower(k)
		if lk == "authorization" {
			continue
		}
		cleaned := make([]string, len(vals))
		for i, v := range vals {
			cleaned[i] = collapseSpaces(v)
		}
		headers[lk] = strings.Join(cleaned, ",")
	}

	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var canonicalHeaders strings.Builder
	for _, k := range keys {
		canonicalHeaders.WriteString(k)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(headers[k])
		canonicalHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(keys, ";")

	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, s.cfg.Region, s3ServiceName)
	reqHash := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		hex.EncodeToString(reqHash[:]),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.cfg.SecretAccessKey), dateStamp)
	kRegion := hmacSHA256(kDate, s.cfg.Region)
	kService := hmacSHA256(kRegion, s3ServiceName)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	req.Header.Set(
		"Authorization",
		fmt.Sprintf(
			"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
			s.cfg.AccessKeyID,
			credentialScope,
			signedHeaders,
			signature,
		),
	)
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func sigV4Encode(s string, encodeSlash bool) string {
	var b strings.Builder
	b.Grow(len(s))
	const hexDigits = "0123456789ABCDEF"
	for i := 0; i < len(s); i++ {
		c := s[i]
		isUnreserved := (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~'
		if isUnreserved || (c == '/' && !encodeSlash) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&0x0F])
	}
	return b.String()
}

func canonicalQueryString(q url.Values) string {
	type pair struct {
		k string
		v string
	}
	pairs := make([]pair, 0, len(q))
	for k, vals := range q {
		ek := sigV4Encode(k, true)
		if len(vals) == 0 {
			pairs = append(pairs, pair{k: ek, v: ""})
			continue
		}
		for _, v := range vals {
			pairs = append(pairs, pair{k: ek, v: sigV4Encode(v, true)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k != pairs[j].k {
			return pairs[i].k < pairs[j].k
		}
		return pairs[i].v < pairs[j].v
	})

	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(p.k)
		b.WriteByte('=')
		b.WriteString(p.v)
	}
	return b.String()
}

func collapseSpaces(s string) string {
	fields := strings.Fields(s)
	return strings.Join(fields, " ")
}

func metaFromS3Headers(ns Namespace, key string, h http.Header, contentLength int64) ObjectMeta {
	size := contentLength
	if size < 0 {
		if raw := strings.TrimSpace(h.Get("Content-Length")); raw != "" {
			if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
				size = n
			}
		}
	}

	var createdAt time.Time
	if lm := strings.TrimSpace(h.Get("Last-Modified")); lm != "" {
		if t, err := http.ParseTime(lm); err == nil {
			createdAt = t.UTC()
		}
	}

	var expiresAt *time.Time
	if raw := strings.TrimSpace(h.Get(s3MetaExpiresAt)); raw != "" {
		if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			u := t.UTC()
			expiresAt = &u
		} else if t, err := time.Parse(time.RFC3339, raw); err == nil {
			u := t.UTC()
			expiresAt = &u
		}
	}

	return ObjectMeta{
		Namespace:   ns,
		Key:         key,
		ContentType: h.Get("Content-Type"),
		Size:        size,
		ExpiresAt:   expiresAt,
		CreatedAt:   createdAt,
	}
}

func s3StatusError(op string, resp *http.Response) error {
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, s3ErrBodyLimit))
	msg := strings.TrimSpace(string(snippet))
	if msg == "" {
		return fmt.Errorf("blobstore: s3 %s failed with status %d", op, resp.StatusCode)
	}
	return fmt.Errorf("blobstore: s3 %s failed with status %d: %s", op, resp.StatusCode, msg)
}

func drainAndClose(rc io.ReadCloser) {
	if rc == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(rc, s3ErrBodyLimit))
	_ = rc.Close()
}
