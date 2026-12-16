package model

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	BotProtocolQQ       = "qq"
	BotProtocolQbob     = "qbob"
	BotProtocolNapCat   = "napcat"
	BotProtocolSnowLuma = "snowluma"

	BotScopeAdminQuota   = "admin_quota"
	BotScopeGroupCheckin = "group_checkin"
	BotScopeRandomDrop   = "random_drop"

	BotActionAdminRecharge = "admin_recharge"
	BotActionAdminDeduct   = "admin_deduct"
	BotActionAdminTransfer = "admin_transfer"
	BotActionAdminBind     = "admin_bind"
	BotActionGroupCheckin  = "group_checkin"
	BotActionRandomDrop    = "random_drop"

	BotAuditStatusApplied  = "applied"
	BotAuditStatusReverted = "reverted"

	BotBindingStatusActive  = "active"
	BotBindingStatusUnbound = "unbound"
)

var (
	ErrBotOpsDisabled        = errors.New("bot ops module is disabled")
	ErrBotClientNotFound     = errors.New("bot client not found")
	ErrBotClientExists       = errors.New("bot_id already exists")
	ErrBotInvalidInput       = errors.New("invalid input")
	ErrBotQuotaLimitExceeded = errors.New("amount exceeds configured single-operation limit")
	ErrBotInsufficientQuota  = errors.New("insufficient user balance for transfer")
	ErrBotSelfTransfer       = errors.New("cannot transfer balance to the same user")
	ErrBotBindTokenInvalid   = errors.New("bind token is invalid, expired, or already used")
	ErrBotBindEmailMismatch  = errors.New("provided email does not match bind token account")
	ErrBotBindEmailRequired  = errors.New("please bind an email address on the site before linking a bot account")
	ErrBotBindAlreadyTaken   = errors.New("this platform account is already bound to another site user")
	ErrBotBindSlotOccupied   = errors.New("target user already has another platform account bound on this protocol")
	ErrBotBindCooldownActive = errors.New("rebind cooldown is still active for this protocol")
	ErrBotNotBound           = errors.New("platform account is not bound to any site user")
	ErrBotAlreadyCheckedIn   = errors.New("already checked in today")
	ErrBotAuditNotFound      = errors.New("audit record not found")
	ErrBotAlreadyReverted    = errors.New("audit record has already been reverted")
)

var botOpsShanghaiLoc = loadBotOpsShanghaiLocation()

func loadBotOpsShanghaiLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// BotOpsNowShanghai returns current time in Asia/Shanghai.
func BotOpsNowShanghai() time.Time {
	return time.Now().In(botOpsShanghaiLoc)
}

// BotOpsTodayDate returns YYYY-MM-DD in Asia/Shanghai.
func BotOpsTodayDate() string {
	return BotOpsNowShanghai().Format("2006-01-02")
}

// BotClient stores registered Bot credentials, scopes, and server-side admin allowlists.
type BotClient struct {
	Id                         int    `json:"id" gorm:"primaryKey;autoIncrement"`
	BotId                      string `json:"bot_id" gorm:"type:varchar(64);uniqueIndex;not null"`
	Name                       string `json:"name" gorm:"type:varchar(128);not null"`
	SecretEncrypted            string `json:"-" gorm:"type:text;not null"`
	Enabled                    bool   `json:"enabled" gorm:"default:true;not null"`
	ScopesJSON                 string `json:"-" gorm:"column:scopes_json;type:text;not null"`
	AllowedAdminIdentitiesJSON string `json:"-" gorm:"column:allowed_admin_identities_json;type:text;not null"`
	AllowedIPsJSON             string `json:"-" gorm:"column:allowed_ips_json;type:text;not null"`
	DailyDropQuotaLimit        int64  `json:"daily_drop_quota_limit" gorm:"default:0;not null"`
	Remark                     string `json:"remark" gorm:"type:varchar(255)"`
	CreatedAt                  int64  `json:"created_at" gorm:"not null"`
	UpdatedAt                  int64  `json:"updated_at" gorm:"not null"`
	LastSeenAt                 int64  `json:"last_seen_at" gorm:"default:0;not null"`

	// Decoded API views (not persisted directly)
	Scopes                 []string `json:"scopes" gorm:"-"`
	AllowedAdminIdentities []string `json:"allowed_admin_identities" gorm:"-"`
	AllowedIPs             []string `json:"allowed_ips" gorm:"-"`
	SecretConfigured       bool     `json:"secret_configured" gorm:"-"`
}

func (BotClient) TableName() string {
	return "bot_clients"
}

func (b *BotClient) HydrateView() {
	b.Scopes = decodeStringSlice(b.ScopesJSON)
	b.AllowedAdminIdentities = decodeStringSlice(b.AllowedAdminIdentitiesJSON)
	b.AllowedIPs = decodeStringSlice(b.AllowedIPsJSON)
	b.SecretConfigured = strings.TrimSpace(b.SecretEncrypted) != ""
}

func (b *BotClient) HasScope(scope string) bool {
	for _, s := range decodeStringSlice(b.ScopesJSON) {
		if strings.EqualFold(strings.TrimSpace(s), scope) {
			return true
		}
	}
	return false
}

func (b *BotClient) IsAdminIdentityAllowed(identity string) bool {
	norm := NormalizeBotIdentity(identity)
	if norm == "" {
		return false
	}
	for _, item := range decodeStringSlice(b.AllowedAdminIdentitiesJSON) {
		if NormalizeBotIdentity(item) == norm {
			return true
		}
	}
	return false
}

func (b *BotClient) IsIPAllowed(clientIP string) bool {
	allowed := decodeStringSlice(b.AllowedIPsJSON)
	if len(allowed) == 0 {
		return true
	}
	ip := net.ParseIP(strings.TrimSpace(clientIP))
	for _, entry := range allowed {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if entry == clientIP {
			return true
		}
		if ip != nil && strings.Contains(entry, "/") {
			if _, cidr, err := net.ParseCIDR(entry); err == nil && cidr.Contains(ip) {
				return true
			}
		}
	}
	return false
}

// BotUserBinding stores cross-protocol (qq + qbob) bindings between platform accounts and site users.
type BotUserBinding struct {
	Id                  int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId              int    `json:"user_id" gorm:"index;not null"`
	Protocol            string `json:"protocol" gorm:"type:varchar(16);index;not null"`
	PlatformUserId      string `json:"platform_user_id" gorm:"type:varchar(128);index;not null"`
	Status              string `json:"status" gorm:"type:varchar(16);index;not null;default:'active'"`
	BoundAt             int64  `json:"bound_at" gorm:"not null;default:0"`
	UnboundAt           int64  `json:"unbound_at" gorm:"not null;default:0"`
	RebindCooldownUntil int64  `json:"rebind_cooldown_until" gorm:"not null;default:0"`
	BoundByBotId        string `json:"bound_by_bot_id" gorm:"type:varchar(64)"`
	UpdatedAt           int64  `json:"updated_at" gorm:"not null;default:0"`
}

func (BotUserBinding) TableName() string {
	return "bot_user_bindings"
}

// BotBindToken stores short-lived one-time bind codes generated by logged-in users.
type BotBindToken struct {
	Id        int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId    int    `json:"user_id" gorm:"index;not null"`
	Email     string `json:"email" gorm:"type:varchar(128);not null"`
	TokenHash string `json:"-" gorm:"type:varchar(64);uniqueIndex;not null"`
	ExpiresAt int64  `json:"expires_at" gorm:"index;not null"`
	UsedAt    int64  `json:"used_at" gorm:"default:0;not null"`
	CreatedAt int64  `json:"created_at" gorm:"not null"`
}

func (BotBindToken) TableName() string {
	return "bot_bind_tokens"
}

// BotAuditLog records every balance-affecting operation triggered by a Bot, supporting atomic rollback.
type BotAuditLog struct {
	Id                     int    `json:"id" gorm:"primaryKey;autoIncrement"`
	OpId                   string `json:"op_id" gorm:"type:varchar(48);uniqueIndex;not null"`
	IdempotencyKey         string `json:"idempotency_key" gorm:"type:varchar(160);uniqueIndex;not null"`
	BotId                  string `json:"bot_id" gorm:"type:varchar(64);index;not null"`
	Protocol               string `json:"protocol" gorm:"type:varchar(24);not null"`
	ChatScene              string `json:"chat_scene" gorm:"type:varchar(96)"`
	Action                 string `json:"action" gorm:"type:varchar(32);index;not null"`
	OperatorIdentity       string `json:"operator_identity" gorm:"type:varchar(128);index;not null"`
	TargetUserId           int    `json:"target_user_id" gorm:"index;not null"`
	TargetUsername         string `json:"target_username" gorm:"type:varchar(64)"`
	PeerUserId             int    `json:"peer_user_id" gorm:"index;default:0;not null"`
	PeerUsername           string `json:"peer_username" gorm:"type:varchar(64)"`
	DeltaQuota             int64  `json:"delta_quota" gorm:"not null"`
	TargetBeforeQuota      int64  `json:"target_before_quota" gorm:"not null"`
	TargetAfterQuota       int64  `json:"target_after_quota" gorm:"not null"`
	PeerBeforeQuota        int64  `json:"peer_before_quota" gorm:"default:0;not null"`
	PeerAfterQuota         int64  `json:"peer_after_quota" gorm:"default:0;not null"`
	Reason                 string `json:"reason" gorm:"type:varchar(255)"`
	MetaJSON               string `json:"meta_json" gorm:"column:meta_json;type:text"`
	Status                 string `json:"status" gorm:"type:varchar(16);index;not null;default:'applied'"`
	RevertedAt             int64  `json:"reverted_at" gorm:"default:0;not null"`
	RevertedByAdminId      int    `json:"reverted_by_admin_id" gorm:"default:0;not null"`
	RevertedByUsername     string `json:"reverted_by_username" gorm:"type:varchar(64)"`
	RevertReason           string `json:"revert_reason" gorm:"type:varchar(255)"`
	RevertTargetAfterQuota int64  `json:"revert_target_after_quota" gorm:"default:0;not null"`
	RevertPeerAfterQuota   int64  `json:"revert_peer_after_quota" gorm:"default:0;not null"`
	CreatedAt              int64  `json:"created_at" gorm:"index;not null"`
}

func (BotAuditLog) TableName() string {
	return "bot_audit_logs"
}

// BotDropDailyStat tracks daily random-drop totals & cooldowns atomically per scope.
type BotDropDailyStat struct {
	Id         int    `json:"id" gorm:"primaryKey;autoIncrement"`
	StatDate   string `json:"stat_date" gorm:"type:varchar(10);not null;uniqueIndex:idx_bot_drop_stat_unique"`
	ScopeType  string `json:"scope_type" gorm:"type:varchar(16);not null;uniqueIndex:idx_bot_drop_stat_unique"`
	ScopeKey   string `json:"scope_key" gorm:"type:varchar(96);not null;uniqueIndex:idx_bot_drop_stat_unique"`
	UsedQuota  int64  `json:"used_quota" gorm:"not null;default:0"`
	DropCount  int    `json:"drop_count" gorm:"not null;default:0"`
	LastDropAt int64  `json:"last_drop_at" gorm:"not null;default:0"`
}

func (BotDropDailyStat) TableName() string {
	return "bot_drop_daily_stats"
}

// MigrateBotOps migrates all Bot Ops tables and creates partial unique indexes on PostgreSQL/SQLite.
func MigrateBotOps() error {
	return MigrateBotOpsWithDB(DB)
}

func MigrateBotOpsWithDB(db *gorm.DB) error {
	if err := db.AutoMigrate(
		&BotClient{},
		&BotUserBinding{},
		&BotBindToken{},
		&BotAuditLog{},
		&BotDropDailyStat{},
	); err != nil {
		return err
	}
	dialect := db.Dialector.Name()
	if dialect == "postgres" || dialect == "sqlite" {
		if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_bot_bindings_active_platform ON bot_user_bindings (protocol, platform_user_id) WHERE status = 'active'`).Error; err != nil {
			return err
		}
		if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_bot_bindings_active_user_proto ON bot_user_bindings (user_id, protocol) WHERE status = 'active'`).Error; err != nil {
			return err
		}
	}
	return nil
}

func botOpsCipherKey() []byte {
	secret := common.CryptoSecret
	if strings.TrimSpace(secret) == "" {
		secret = "new-api-botops-local-fallback-key"
	}
	sum := sha256.Sum256([]byte("botops-secret-v1:" + secret))
	return sum[:]
}

// EncryptBotSecret encrypts a Bot HMAC secret at rest using AES-256-GCM.
func EncryptBotSecret(plaintext string) (string, error) {
	block, err := aes.NewCipher(botOpsCipherKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return "v1:" + base64.StdEncoding.EncodeToString(ciphertext), nil
}

// DecryptBotSecret decrypts an AES-256-GCM Bot secret.
func DecryptBotSecret(encoded string) (string, error) {
	raw := strings.TrimPrefix(encoded, "v1:")
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(botOpsCipherKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", errors.New("corrupted bot secret payload")
	}
	nonce, ciphertext := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

// GenerateBotSecret creates a 32-byte cryptographically random hex secret.
func GenerateBotSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", err
	}
	return "nbot_" + hex.EncodeToString(buf), nil
}

// GenerateBotOpId generates a unique readable operation ID like BOP-20261216-142530-9f3a.
func GenerateBotOpId() string {
	buf := make([]byte, 3)
	_, _ = io.ReadFull(rand.Reader, buf)
	return fmt.Sprintf("BOP-%s-%s", BotOpsNowShanghai().Format("20060102-150405"), hex.EncodeToString(buf))
}

// SecureRandomInt64Range returns a cryptographically uniform integer in [minVal, maxVal].
func SecureRandomInt64Range(minVal, maxVal int64) (int64, error) {
	if maxVal <= minVal {
		return minVal, nil
	}
	diff := maxVal - minVal + 1
	n, err := rand.Int(rand.Reader, big.NewInt(diff))
	if err != nil {
		return 0, err
	}
	return minVal + n.Int64(), nil
}

// NormalizeBindingProtocol collapses napcat/snowluma/onebot_v11 into "qq", and keeps "qbob" separate.
func NormalizeBindingProtocol(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case BotProtocolQQ, BotProtocolNapCat, BotProtocolSnowLuma, "onebot", "onebot_v11":
		return BotProtocolQQ, nil
	case BotProtocolQbob, "builtin_qbob":
		return BotProtocolQbob, nil
	default:
		return "", fmt.Errorf("%w: unsupported protocol %q", ErrBotInvalidInput, raw)
	}
}

// NormalizeBotIdentity canonicalizes platform identity strings like "qq:2638412579" or "qbob:102030:987654321012345".
func NormalizeBotIdentity(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parts := strings.SplitN(trimmed, ":", 2)
	if len(parts) != 2 {
		return strings.ToLower(trimmed)
	}
	prefix := strings.ToLower(strings.TrimSpace(parts[0]))
	rest := strings.TrimSpace(parts[1])
	if prefix == BotProtocolNapCat || prefix == BotProtocolSnowLuma || prefix == "onebot" || prefix == "onebot_v11" {
		prefix = BotProtocolQQ
	}
	if prefix == "builtin_qbob" {
		prefix = BotProtocolQbob
	}
	if rest == "" {
		return ""
	}
	return prefix + ":" + rest
}

// MaskEmail masks an email address for group-safe display (e.g. "2638412579@qq.com" -> "263***@qq.com").
func MaskEmail(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return ""
	}
	at := strings.Index(email, "@")
	if at <= 0 {
		return "***"
	}
	local := email[:at]
	domain := email[at:]
	if len(local) <= 2 {
		return local[:1] + "***" + domain
	}
	if len(local) <= 5 {
		return local[:2] + "***" + domain
	}
	return local[:3] + "***" + domain
}

// MaskPlatformId masks a QQ number or Qbob virtual ID for safe audit display.
func MaskPlatformId(id string) string {
	trimmed := strings.TrimSpace(id)
	if len(trimmed) <= 4 {
		return "***"
	}
	if len(trimmed) <= 8 {
		return trimmed[:2] + "***" + trimmed[len(trimmed)-2:]
	}
	return trimmed[:3] + "***" + trimmed[len(trimmed)-3:]
}

func encodeStringSlice(items []string) string {
	cleaned := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, s := range items {
		v := strings.TrimSpace(s)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		cleaned = append(cleaned, v)
	}
	raw, _ := json.Marshal(cleaned)
	return string(raw)
}

func decodeStringSlice(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []string{}
	}
	if out == nil {
		return []string{}
	}
	return out
}

// BotClientCreateInput defines fields for creating a new registered Bot client.
type BotClientCreateInput struct {
	BotId                  string   `json:"bot_id"`
	Name                   string   `json:"name"`
	Enabled                *bool    `json:"enabled"`
	Scopes                 []string `json:"scopes"`
	AllowedAdminIdentities []string `json:"allowed_admin_identities"`
	AllowedIPs             []string `json:"allowed_ips"`
	DailyDropQuotaLimit    int64    `json:"daily_drop_quota_limit"`
	Remark                 string   `json:"remark"`
}

func CreateBotClient(input BotClientCreateInput) (*BotClient, string, error) {
	botId := strings.TrimSpace(input.BotId)
	name := strings.TrimSpace(input.Name)
	if botId == "" || name == "" || len(botId) > 64 {
		return nil, "", fmt.Errorf("%w: bot_id and name are required", ErrBotInvalidInput)
	}
	if input.DailyDropQuotaLimit < 0 {
		return nil, "", fmt.Errorf("%w: daily_drop_quota_limit cannot be negative", ErrBotInvalidInput)
	}
	var existing int64
	if err := DB.Model(&BotClient{}).Where("bot_id = ?", botId).Count(&existing).Error; err != nil {
		return nil, "", err
	}
	if existing > 0 {
		return nil, "", ErrBotClientExists
	}

	plainSecret, err := GenerateBotSecret()
	if err != nil {
		return nil, "", err
	}
	encSecret, err := EncryptBotSecret(plainSecret)
	if err != nil {
		return nil, "", err
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	scopes := input.Scopes
	if len(scopes) == 0 {
		scopes = []string{BotScopeAdminQuota, BotScopeGroupCheckin, BotScopeRandomDrop}
	}
	normAdmins := make([]string, 0, len(input.AllowedAdminIdentities))
	for _, id := range input.AllowedAdminIdentities {
		if n := NormalizeBotIdentity(id); n != "" {
			normAdmins = append(normAdmins, n)
		}
	}
	now := time.Now().Unix()
	client := &BotClient{
		BotId:                      botId,
		Name:                       name,
		SecretEncrypted:            encSecret,
		Enabled:                    enabled,
		ScopesJSON:                 encodeStringSlice(scopes),
		AllowedAdminIdentitiesJSON: encodeStringSlice(normAdmins),
		AllowedIPsJSON:             encodeStringSlice(input.AllowedIPs),
		DailyDropQuotaLimit:        input.DailyDropQuotaLimit,
		Remark:                     strings.TrimSpace(input.Remark),
		CreatedAt:                  now,
		UpdatedAt:                  now,
	}
	if err := DB.Create(client).Error; err != nil {
		return nil, "", err
	}
	client.HydrateView()
	return client, plainSecret, nil
}

func UpdateBotClient(id int, input BotClientCreateInput) (*BotClient, error) {
	var client BotClient
	if err := DB.First(&client, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrBotClientNotFound
		}
		return nil, err
	}
	if strings.TrimSpace(input.Name) != "" {
		client.Name = strings.TrimSpace(input.Name)
	}
	if input.Enabled != nil {
		client.Enabled = *input.Enabled
	}
	if input.Scopes != nil {
		client.ScopesJSON = encodeStringSlice(input.Scopes)
	}
	if input.AllowedAdminIdentities != nil {
		normAdmins := make([]string, 0, len(input.AllowedAdminIdentities))
		for _, item := range input.AllowedAdminIdentities {
			if n := NormalizeBotIdentity(item); n != "" {
				normAdmins = append(normAdmins, n)
			}
		}
		client.AllowedAdminIdentitiesJSON = encodeStringSlice(normAdmins)
	}
	if input.AllowedIPs != nil {
		client.AllowedIPsJSON = encodeStringSlice(input.AllowedIPs)
	}
	if input.DailyDropQuotaLimit >= 0 {
		client.DailyDropQuotaLimit = input.DailyDropQuotaLimit
	}
	client.Remark = strings.TrimSpace(input.Remark)
	client.UpdatedAt = time.Now().Unix()
	if err := DB.Save(&client).Error; err != nil {
		return nil, err
	}
	client.HydrateView()
	return &client, nil
}

func RotateBotClientSecret(id int) (*BotClient, string, error) {
	var client BotClient
	if err := DB.First(&client, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", ErrBotClientNotFound
		}
		return nil, "", err
	}
	plainSecret, err := GenerateBotSecret()
	if err != nil {
		return nil, "", err
	}
	encSecret, err := EncryptBotSecret(plainSecret)
	if err != nil {
		return nil, "", err
	}
	client.SecretEncrypted = encSecret
	client.UpdatedAt = time.Now().Unix()
	if err := DB.Model(&client).Updates(map[string]any{
		"secret_encrypted": encSecret,
		"updated_at":       client.UpdatedAt,
	}).Error; err != nil {
		return nil, "", err
	}
	client.HydrateView()
	return &client, plainSecret, nil
}

func DeleteBotClient(id int) error {
	res := DB.Delete(&BotClient{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrBotClientNotFound
	}
	return nil
}

func ListBotClients() ([]*BotClient, error) {
	var clients []*BotClient
	if err := DB.Order("id ASC").Find(&clients).Error; err != nil {
		return nil, err
	}
	for _, c := range clients {
		c.HydrateView()
	}
	return clients, nil
}

func GetBotClientByBotId(botId string) (*BotClient, error) {
	var client BotClient
	if err := DB.Where("bot_id = ?", strings.TrimSpace(botId)).First(&client).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrBotClientNotFound
		}
		return nil, err
	}
	client.HydrateView()
	return &client, nil
}

func TouchBotClientLastSeen(id int) {
	now := time.Now().Unix()
	_ = DB.Model(&BotClient{}).Where("id = ?", id).Update("last_seen_at", now).Error
}
