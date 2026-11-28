package crypto

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"github.com/user00265/signalbook/internal/id"
)

const (
	pluginName         = "signalbook:crypto"
	cbUUIDv7           = "signalbook:uuidv7"
	cbEncryptCreate    = "signalbook:encrypt_create"
	cbEncryptUpdate    = "signalbook:encrypt_update"
	cbDecryptQuery     = "signalbook:decrypt_query"
	encryptTagKey      = "encrypt"
	encryptTagRequired = "true"
)

var (
	// ErrMissingPrimaryKey is returned when encrypting or decrypting a row without a primary key value.
	ErrMissingPrimaryKey = errors.New("crypto: primary key is required when touching encrypted columns")
	// ErrUnsupportedFieldType is returned when an encrypt:"true" tag is placed on a field other than string, *string, or []byte.
	ErrUnsupportedFieldType = errors.New("crypto: encrypt tag only supports string, *string, and []byte fields")
)

// GORMPlugin registers GORM callbacks for UUIDv7 primary key generation and
// transparent envelope encryption/decryption of fields tagged `encrypt:"true"`.
type GORMPlugin struct {
	kr *Keyring
}

// NewGORMPlugin constructs a GORMPlugin backed by kr.
func NewGORMPlugin(kr *Keyring) *GORMPlugin {
	return &GORMPlugin{kr: kr}
}

// Name implements gorm.Plugin.
func (p *GORMPlugin) Name() string {
	return pluginName
}

// Initialize implements gorm.Plugin by registering create, update, and query callbacks.
func (p *GORMPlugin) Initialize(db *gorm.DB) error {
	if p.kr == nil {
		return errors.New("crypto: GORMPlugin requires a non-nil Keyring")
	}

	if err := db.Callback().Create().Before("gorm:create").Register(cbUUIDv7, p.beforeCreateUUIDv7); err != nil {
		return fmt.Errorf("crypto: register %s callback: %w", cbUUIDv7, err)
	}
	if err := db.Callback().Create().Before("gorm:create").After(cbUUIDv7).Register(cbEncryptCreate, p.beforeCreateEncrypt); err != nil {
		return fmt.Errorf("crypto: register %s callback: %w", cbEncryptCreate, err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register(cbEncryptUpdate, p.beforeUpdateEncrypt); err != nil {
		return fmt.Errorf("crypto: register %s callback: %w", cbEncryptUpdate, err)
	}
	if err := db.Callback().Query().After("gorm:query").Register(cbDecryptQuery, p.afterQueryDecrypt); err != nil {
		return fmt.Errorf("crypto: register %s callback: %w", cbDecryptQuery, err)
	}

	return nil
}

func (p *GORMPlugin) beforeCreateUUIDv7(tx *gorm.DB) {
	if tx.Error != nil || tx.Statement == nil || tx.Statement.Schema == nil {
		return
	}

	pkField := tx.Statement.Schema.PrioritizedPrimaryField
	if pkField == nil || pkField.Name != "ID" || pkField.FieldType.Kind() != reflect.String {
		return
	}

	rv := indirectValue(tx.Statement.ReflectValue)
	switch rv.Kind() {
	case reflect.Struct:
		if err := assignUUIDv7IfZero(tx.Statement.Context, pkField, rv); err != nil {
			_ = tx.AddError(err)
		}
	case reflect.Slice, reflect.Array:
		for i := range rv.Len() {
			elem := rv.Index(i)
			if elem.Kind() == reflect.Pointer && elem.IsNil() {
				continue
			}
			if err := assignUUIDv7IfZero(tx.Statement.Context, pkField, elem); err != nil {
				_ = tx.AddError(err)
				return
			}
		}
	}
}

func (p *GORMPlugin) beforeCreateEncrypt(tx *gorm.DB) {
	if tx.Error != nil || tx.Statement == nil || tx.Statement.Schema == nil {
		return
	}

	fields := encryptedFields(tx.Statement.Schema)
	if len(fields) == 0 {
		return
	}

	table := statementTable(tx.Statement)
	rv := indirectValue(tx.Statement.ReflectValue)

	switch rv.Kind() {
	case reflect.Struct:
		if err := p.encryptStruct(tx.Statement.Context, tx.Statement.Schema, table, fields, rv, ""); err != nil {
			_ = tx.AddError(err)
		}
	case reflect.Slice, reflect.Array:
		for i := range rv.Len() {
			elem := rv.Index(i)
			if elem.Kind() == reflect.Pointer && elem.IsNil() {
				continue
			}
			if err := p.encryptStruct(tx.Statement.Context, tx.Statement.Schema, table, fields, elem, ""); err != nil {
				_ = tx.AddError(err)
				return
			}
		}
	}
}

func (p *GORMPlugin) beforeUpdateEncrypt(tx *gorm.DB) {
	if tx.Error != nil || tx.Statement == nil || tx.Statement.Schema == nil {
		return
	}

	fields := encryptedFields(tx.Statement.Schema)
	if len(fields) == 0 {
		return
	}

	table := statementTable(tx.Statement)
	modelRowID := extractRowIDFromAny(tx.Statement.Context, tx.Statement.Schema, tx.Statement.Model)

	if m, ok := asStringMap(tx.Statement.Dest); ok {
		if err := p.encryptUpdateMap(table, fields, m, modelRowID); err != nil {
			_ = tx.AddError(err)
		}
		return
	}

	rv := indirectValue(tx.Statement.ReflectValue)
	switch rv.Kind() {
	case reflect.Struct:
		if err := p.encryptStruct(tx.Statement.Context, tx.Statement.Schema, table, fields, rv, modelRowID); err != nil {
			_ = tx.AddError(err)
		}
	case reflect.Slice, reflect.Array:
		for i := range rv.Len() {
			elem := rv.Index(i)
			if elem.Kind() == reflect.Pointer && elem.IsNil() {
				continue
			}
			if err := p.encryptStruct(tx.Statement.Context, tx.Statement.Schema, table, fields, elem, ""); err != nil {
				_ = tx.AddError(err)
				return
			}
		}
	}
}

func (p *GORMPlugin) afterQueryDecrypt(tx *gorm.DB) {
	if tx.Error != nil || tx.Statement == nil || tx.Statement.Schema == nil || tx.RowsAffected == 0 {
		return
	}

	fields := encryptedFields(tx.Statement.Schema)
	if len(fields) == 0 {
		return
	}

	table := statementTable(tx.Statement)
	rv := indirectValue(tx.Statement.ReflectValue)

	switch rv.Kind() {
	case reflect.Struct:
		if err := p.decryptStruct(tx.Statement.Context, tx.Statement.Schema, table, fields, rv); err != nil {
			_ = tx.AddError(err)
		}
	case reflect.Slice, reflect.Array:
		for i := range rv.Len() {
			elem := rv.Index(i)
			if elem.Kind() == reflect.Pointer && elem.IsNil() {
				continue
			}
			if err := p.decryptStruct(tx.Statement.Context, tx.Statement.Schema, table, fields, elem); err != nil {
				_ = tx.AddError(err)
				return
			}
		}
	}
}

func (p *GORMPlugin) encryptStruct(ctx context.Context, s *schema.Schema, table string, fields []*schema.Field, elem reflect.Value, fallbackRowID string) error {
	rowID := extractRowID(ctx, s, elem)
	if rowID == "" {
		rowID = fallbackRowID
	}

	for _, field := range fields {
		val, isZero := field.ValueOf(ctx, elem)
		if isZero {
			continue
		}
		if rowID == "" {
			return ErrMissingPrimaryKey
		}

		encVal, err := p.encryptValue(table, field.DBName, rowID, val)
		if err != nil {
			return err
		}
		if err := field.Set(ctx, elem, encVal); err != nil {
			return fmt.Errorf("crypto: set encrypted field %s: %w", field.Name, err)
		}
	}
	return nil
}

func (p *GORMPlugin) encryptUpdateMap(table string, fields []*schema.Field, values map[string]any, rowID string) error {
	byKey := make(map[string]*schema.Field, len(fields)*2)
	for _, f := range fields {
		byKey[f.DBName] = f
		byKey[f.Name] = f
	}

	for k, v := range values {
		field, ok := byKey[k]
		if !ok {
			continue
		}
		if rowID == "" {
			return ErrMissingPrimaryKey
		}
		if isEmptyEncryptableValue(v) {
			continue
		}
		encVal, err := p.encryptValue(table, field.DBName, rowID, v)
		if err != nil {
			return err
		}
		values[k] = encVal
	}
	return nil
}

func (p *GORMPlugin) decryptStruct(ctx context.Context, s *schema.Schema, table string, fields []*schema.Field, elem reflect.Value) error {
	rowID := extractRowID(ctx, s, elem)

	for _, field := range fields {
		val, isZero := field.ValueOf(ctx, elem)
		if isZero {
			continue
		}
		if rowID == "" {
			return ErrMissingPrimaryKey
		}

		decVal, err := p.decryptValue(table, field.DBName, rowID, val)
		if err != nil {
			return err
		}
		if err := field.Set(ctx, elem, decVal); err != nil {
			return fmt.Errorf("crypto: set decrypted field %s: %w", field.Name, err)
		}
	}
	return nil
}

func (p *GORMPlugin) encryptValue(table, column, rowID string, val any) (any, error) {
	switch v := val.(type) {
	case string:
		ct, err := p.kr.Encrypt(table, column, rowID, []byte(v))
		if err != nil {
			return nil, err
		}
		return base64.StdEncoding.EncodeToString(ct), nil
	case *string:
		if v == nil || *v == "" {
			return v, nil
		}
		ct, err := p.kr.Encrypt(table, column, rowID, []byte(*v))
		if err != nil {
			return nil, err
		}
		encoded := base64.StdEncoding.EncodeToString(ct)
		return &encoded, nil
	case []byte:
		if len(v) == 0 {
			return v, nil
		}
		return p.kr.Encrypt(table, column, rowID, v)
	default:
		return nil, fmt.Errorf("%w: %T", ErrUnsupportedFieldType, val)
	}
}

func (p *GORMPlugin) decryptValue(table, column, rowID string, val any) (any, error) {
	switch v := val.(type) {
	case string:
		if v == "" {
			return v, nil
		}
		raw, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			return nil, fmt.Errorf("%w: decode base64 for %s.%s: %w", ErrInvalidCiphertext, table, column, err)
		}
		pt, err := p.kr.Decrypt(table, column, rowID, raw)
		if err != nil {
			return nil, err
		}
		return string(pt), nil
	case *string:
		if v == nil || *v == "" {
			return v, nil
		}
		raw, err := base64.StdEncoding.DecodeString(*v)
		if err != nil {
			return nil, fmt.Errorf("%w: decode base64 for %s.%s: %w", ErrInvalidCiphertext, table, column, err)
		}
		pt, err := p.kr.Decrypt(table, column, rowID, raw)
		if err != nil {
			return nil, err
		}
		s := string(pt)
		return &s, nil
	case []byte:
		if len(v) == 0 {
			return v, nil
		}
		return p.kr.Decrypt(table, column, rowID, v)
	default:
		return nil, fmt.Errorf("%w: %T", ErrUnsupportedFieldType, val)
	}
}

func assignUUIDv7IfZero(ctx context.Context, pkField *schema.Field, elem reflect.Value) error {
	_, isZero := pkField.ValueOf(ctx, elem)
	if !isZero {
		return nil
	}
	newID, err := id.New()
	if err != nil {
		return fmt.Errorf("crypto: generate UUIDv7 primary key: %w", err)
	}
	if err := pkField.Set(ctx, elem, newID); err != nil {
		return fmt.Errorf("crypto: set UUIDv7 primary key: %w", err)
	}
	return nil
}

func encryptedFields(s *schema.Schema) []*schema.Field {
	var out []*schema.Field
	for _, f := range s.Fields {
		if f.StructField.Tag.Get(encryptTagKey) == encryptTagRequired {
			out = append(out, f)
		}
	}
	return out
}

func statementTable(stmt *gorm.Statement) string {
	if stmt.Table != "" {
		return stmt.Table
	}
	if stmt.Schema != nil {
		return stmt.Schema.Table
	}
	return ""
}

func extractRowID(ctx context.Context, s *schema.Schema, elem reflect.Value) string {
	if s == nil || s.PrioritizedPrimaryField == nil {
		return ""
	}
	val, isZero := s.PrioritizedPrimaryField.ValueOf(ctx, elem)
	if isZero || val == nil {
		return ""
	}
	if str, ok := val.(string); ok {
		return str
	}
	return fmt.Sprint(val)
}

func extractRowIDFromAny(ctx context.Context, s *schema.Schema, modelVal any) string {
	if modelVal == nil || s == nil {
		return ""
	}
	rv := indirectValue(reflect.ValueOf(modelVal))
	if !rv.IsValid() || rv.Kind() != reflect.Struct || rv.Type() != s.ModelType {
		return ""
	}
	return extractRowID(ctx, s, rv)
}

func indirectValue(rv reflect.Value) reflect.Value {
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return rv
		}
		rv = rv.Elem()
	}
	return rv
}

func asStringMap(v any) (map[string]any, bool) {
	switch m := v.(type) {
	case map[string]any:
		return m, true
	case *map[string]any:
		if m != nil {
			return *m, true
		}
	}
	return nil, false
}

func isEmptyEncryptableValue(v any) bool {
	if v == nil {
		return true
	}
	switch val := v.(type) {
	case string:
		return val == ""
	case *string:
		return val == nil || *val == ""
	case []byte:
		return len(val) == 0
	default:
		return false
	}
}
