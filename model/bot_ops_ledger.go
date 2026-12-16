package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BotResolvedUser is a desensitized user view returned to Bots for target confirmation.
type BotResolvedUser struct {
	Id          int     `json:"id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"display_name"`
	MaskedEmail string  `json:"masked_email"`
	Quota       int64   `json:"quota"`
	Amount      float64 `json:"amount"`
	UsedQuota   int64   `json:"used_quota"`
	Group       string  `json:"group"`
	Status      int     `json:"status"`
	MatchType   string  `json:"match_type"` // exact_id, exact_email, exact_username, exact_display_name, fuzzy
}

// BotResolveResult describes candidate resolution for natural language or command lookup.
type BotResolveResult struct {
	Query      string            `json:"query"`
	ExactMatch bool              `json:"exact_match"`
	Ambiguous  bool              `json:"ambiguous"`
	Candidates []BotResolvedUser `json:"candidates"`
}

// BotAmountToQuota converts currency amount (1:1 RMB/USD face value) into integer quota units.
func BotAmountToQuota(amount float64) (int64, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("%w: amount must be positive", ErrBotInvalidInput)
	}
	d := decimal.NewFromFloat(amount)
	if d.Round(2).Cmp(d) != 0 {
		return 0, fmt.Errorf("%w: amount supports at most 2 decimal places", ErrBotInvalidInput)
	}
	qpu := common.QuotaPerUnit
	if qpu <= 0 {
		qpu = 500000
	}
	q := d.Mul(decimal.NewFromFloat(qpu)).Round(0)
	if !q.IsInteger() || q.IntPart() <= 0 {
		return 0, fmt.Errorf("%w: computed quota must be positive", ErrBotInvalidInput)
	}
	return q.IntPart(), nil
}

// BotQuotaToAmount converts integer quota units back into display currency rounded to 4 decimals.
func BotQuotaToAmount(quota int64) float64 {
	qpu := common.QuotaPerUnit
	if qpu <= 0 {
		qpu = 500000
	}
	f, _ := decimal.NewFromInt(quota).Div(decimal.NewFromFloat(qpu)).Round(4).Float64()
	return f
}

// secureRandomCentQuotaRange picks a random quota in [minQ, maxQ] aligned to ¥0.01 cents whenever possible.
func secureRandomCentQuotaRange(minQ, maxQ int64) (int64, error) {
	if maxQ <= minQ {
		return minQ, nil
	}
	qpu := int64(common.QuotaPerUnit)
	if qpu <= 0 {
		qpu = 500000
	}
	centStep := qpu / 100
	if centStep > 1 && minQ%centStep == 0 && maxQ%centStep == 0 {
		k, err := SecureRandomInt64Range(minQ/centStep, maxQ/centStep)
		if err != nil {
			return 0, err
		}
		return k * centStep, nil
	}
	return SecureRandomInt64Range(minQ, maxQ)
}

// BotResolveUsers searches users with exact-match priority and desensitized email output.
func BotResolveUsers(query string, limit int) (*BotResolveResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, fmt.Errorf("%w: query is required", ErrBotInvalidInput)
	}
	if limit <= 0 || limit > 20 {
		limit = 8
	}

	toResolved := func(u User, matchType string) BotResolvedUser {
		return BotResolvedUser{
			Id:          u.Id,
			Username:    u.Username,
			DisplayName: u.DisplayName,
			MaskedEmail: MaskEmail(u.Email),
			Quota:       int64(u.Quota),
			Amount:      BotQuotaToAmount(int64(u.Quota)),
			UsedQuota:   int64(u.UsedQuota),
			Group:       u.Group,
			Status:      u.Status,
			MatchType:   matchType,
		}
	}

	// 1. Explicit UID prefix like "id:2", "uid:2", "#2", or pure numeric ID
	trimmedID := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(q), "uid:"), "id:"), "#")
	if idVal, err := strconv.Atoi(trimmedID); err == nil && idVal > 0 {
		var u User
		if err := DB.First(&u, idVal).Error; err == nil {
			return &BotResolveResult{
				Query:      q,
				ExactMatch: true,
				Ambiguous:  false,
				Candidates: []BotResolvedUser{toResolved(u, "exact_id")},
			}, nil
		}
	}

	// 2. Exact email match
	if strings.Contains(q, "@") {
		var users []User
		if err := DB.Where("LOWER(email) = ?", strings.ToLower(q)).Limit(limit).Find(&users).Error; err != nil {
			return nil, err
		}
		if len(users) > 0 {
			cands := make([]BotResolvedUser, 0, len(users))
			for _, u := range users {
				cands = append(cands, toResolved(u, "exact_email"))
			}
			return &BotResolveResult{
				Query:      q,
				ExactMatch: len(cands) == 1,
				Ambiguous:  len(cands) > 1,
				Candidates: cands,
			}, nil
		}
	}

	// 3. Exact username match
	{
		var u User
		if err := DB.Where("username = ?", q).First(&u).Error; err == nil {
			return &BotResolveResult{
				Query:      q,
				ExactMatch: true,
				Ambiguous:  false,
				Candidates: []BotResolvedUser{toResolved(u, "exact_username")},
			}, nil
		}
	}

	// 4. Exact display_name match (note: display_name is NOT unique, so >=2 is ambiguous!)
	{
		var users []User
		if err := DB.Where("display_name = ?", q).Order("id ASC").Limit(limit).Find(&users).Error; err != nil {
			return nil, err
		}
		if len(users) > 0 {
			cands := make([]BotResolvedUser, 0, len(users))
			for _, u := range users {
				cands = append(cands, toResolved(u, "exact_display_name"))
			}
			return &BotResolveResult{
				Query:      q,
				ExactMatch: len(cands) == 1,
				Ambiguous:  len(cands) > 1,
				Candidates: cands,
			}, nil
		}
	}

	// 5. Case-insensitive fuzzy search across username / display_name / email
	like := "%" + strings.ToLower(q) + "%"
	var users []User
	if err := DB.Where("LOWER(username) LIKE ? OR LOWER(display_name) LIKE ? OR LOWER(email) LIKE ?", like, like, like).
		Order("id ASC").Limit(limit).Find(&users).Error; err != nil {
		return nil, err
	}
	cands := make([]BotResolvedUser, 0, len(users))
	for _, u := range users {
		cands = append(cands, toResolved(u, "fuzzy"))
	}
	return &BotResolveResult{
		Query:      q,
		ExactMatch: false,
		Ambiguous:  len(cands) > 1,
		Candidates: cands,
	}, nil
}

// BotAdjustQuotaInput represents a Bot admin recharge or deduct request.
type BotAdjustQuotaInput struct {
	BotId            string
	Protocol         string
	ChatScene        string
	OperatorIdentity string
	IdempotencyKey   string
	TargetUserId     int
	Operation        string // "recharge" | "deduct"
	Quota            int64  // positive integer quota magnitude
	Reason           string
}

// BotAdminAdjustQuota atomically adjusts a user's balance and writes an idempotent BotAuditLog.
func BotAdminAdjustQuota(input BotAdjustQuotaInput) (*BotAuditLog, bool, error) {
	cfg := GetBotOpsSettings()
	if !cfg.Enabled {
		return nil, false, ErrBotOpsDisabled
	}
	if input.TargetUserId <= 0 || input.Quota <= 0 || strings.TrimSpace(input.IdempotencyKey) == "" {
		return nil, false, ErrBotInvalidInput
	}
	if input.Quota > cfg.MaxSingleAdminQuota {
		return nil, false, fmt.Errorf("%w: max single operation quota is %d", ErrBotQuotaLimitExceeded, cfg.MaxSingleAdminQuota)
	}
	var action string
	var signedDelta int64
	switch strings.ToLower(strings.TrimSpace(input.Operation)) {
	case "recharge", "add", BotActionAdminRecharge:
		action = BotActionAdminRecharge
		signedDelta = input.Quota
	case "deduct", "subtract", BotActionAdminDeduct:
		action = BotActionAdminDeduct
		signedDelta = -input.Quota
	default:
		return nil, false, fmt.Errorf("%w: operation must be recharge or deduct", ErrBotInvalidInput)
	}

	// Fast idempotency check
	var existing BotAuditLog
	if err := DB.Where("idempotency_key = ?", input.IdempotencyKey).First(&existing).Error; err == nil {
		return &existing, true, nil
	}

	var created BotAuditLog
	var idempotentHit bool
	err := DB.Transaction(func(tx *gorm.DB) error {
		var dup BotAuditLog
		if err := tx.Where("idempotency_key = ?", input.IdempotencyKey).First(&dup).Error; err == nil {
			created = dup
			idempotentHit = true
			return nil
		}

		var user User
		if err := lockForUpdate(tx).First(&user, input.TargetUserId).Error; err != nil {
			return err
		}

		afterDec := decimal.NewFromInt(int64(user.Quota)).Add(decimal.NewFromInt(signedDelta))
		afterQuota, err := common.WalletQuotaFromDecimalStrict(afterDec)
		if err != nil {
			return ErrWalletQuotaLimitExceeded
		}
		if err := tx.Model(&User{}).Where("id = ?", user.Id).Update("quota", afterQuota).Error; err != nil {
			return err
		}

		metaBytes, _ := json.Marshal(map[string]any{
			"masked_email": MaskEmail(user.Email),
			"display_name": user.DisplayName,
		})
		created = BotAuditLog{
			OpId:              GenerateBotOpId(),
			IdempotencyKey:    input.IdempotencyKey,
			BotId:             input.BotId,
			Protocol:          input.Protocol,
			ChatScene:         input.ChatScene,
			Action:            action,
			OperatorIdentity:  NormalizeBotIdentity(input.OperatorIdentity),
			TargetUserId:      user.Id,
			TargetUsername:    user.Username,
			DeltaQuota:        signedDelta,
			TargetBeforeQuota: int64(user.Quota),
			TargetAfterQuota:  int64(afterQuota),
			Reason:            strings.TrimSpace(input.Reason),
			MetaJSON:          string(metaBytes),
			Status:            BotAuditStatusApplied,
			CreatedAt:         time.Now().Unix(),
		}
		return tx.Create(&created).Error
	})
	if err != nil {
		return nil, false, err
	}
	if !idempotentHit {
		if err := cacheIncrUserQuota(created.TargetUserId, signedDelta); err != nil {
			common.SysError(common.LogText("failed to sync bot quota adjustment cache for user %d: %s", created.TargetUserId, err))
		}
		verb := "Bot admin recharge"
		if action == BotActionAdminDeduct {
			verb = "Bot admin deduct"
		}
		RecordLog(created.TargetUserId, LogTypeManage, common.NewMessage("{{verb}} {{quota}} (op {{op_id}}, reason: {{reason}})", map[string]any{
			"verb":   verb,
			"quota":  logger.FormatQuota(int(input.Quota)),
			"op_id":  created.OpId,
			"reason": created.Reason,
		}))
	}
	return &created, idempotentHit, nil
}

// BotTransferQuotaInput represents a Bot admin user-to-user balance transfer.
type BotTransferQuotaInput struct {
	BotId            string
	Protocol         string
	ChatScene        string
	OperatorIdentity string
	IdempotencyKey   string
	FromUserId       int
	ToUserId         int
	Quota            int64 // positive magnitude
	Reason           string
}

// BotAdminTransferQuota atomically moves balance from FromUserId to ToUserId in a deadlock-free transaction.
func BotAdminTransferQuota(input BotTransferQuotaInput) (*BotAuditLog, bool, error) {
	cfg := GetBotOpsSettings()
	if !cfg.Enabled {
		return nil, false, ErrBotOpsDisabled
	}
	if input.FromUserId <= 0 || input.ToUserId <= 0 || input.Quota <= 0 || strings.TrimSpace(input.IdempotencyKey) == "" {
		return nil, false, ErrBotInvalidInput
	}
	if input.FromUserId == input.ToUserId {
		return nil, false, ErrBotSelfTransfer
	}
	if input.Quota > cfg.MaxSingleAdminQuota {
		return nil, false, fmt.Errorf("%w: max single operation quota is %d", ErrBotQuotaLimitExceeded, cfg.MaxSingleAdminQuota)
	}

	var existing BotAuditLog
	if err := DB.Where("idempotency_key = ?", input.IdempotencyKey).First(&existing).Error; err == nil {
		return &existing, true, nil
	}

	var created BotAuditLog
	var idempotentHit bool
	err := DB.Transaction(func(tx *gorm.DB) error {
		var dup BotAuditLog
		if err := tx.Where("idempotency_key = ?", input.IdempotencyKey).First(&dup).Error; err == nil {
			created = dup
			idempotentHit = true
			return nil
		}

		// Lock in ascending user_id order to eliminate deadlock possibility.
		ids := []int{input.FromUserId, input.ToUserId}
		if ids[0] > ids[1] {
			ids[0], ids[1] = ids[1], ids[0]
		}
		var users []User
		if err := lockForUpdate(tx).Where("id IN ?", ids).Order("id ASC").Find(&users).Error; err != nil {
			return err
		}
		if len(users) != 2 {
			return gorm.ErrRecordNotFound
		}
		var fromUser, toUser *User
		for i := range users {
			if users[i].Id == input.FromUserId {
				fromUser = &users[i]
			} else if users[i].Id == input.ToUserId {
				toUser = &users[i]
			}
		}
		if fromUser == nil || toUser == nil {
			return gorm.ErrRecordNotFound
		}
		if int64(fromUser.Quota) < input.Quota {
			return ErrBotInsufficientQuota
		}

		fromAfter, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(fromUser.Quota)).Sub(decimal.NewFromInt(input.Quota)))
		if err != nil {
			return ErrWalletQuotaLimitExceeded
		}
		toAfter, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(toUser.Quota)).Add(decimal.NewFromInt(input.Quota)))
		if err != nil {
			return ErrWalletQuotaLimitExceeded
		}

		if err := tx.Model(&User{}).Where("id = ?", fromUser.Id).Update("quota", fromAfter).Error; err != nil {
			return err
		}
		if err := tx.Model(&User{}).Where("id = ?", toUser.Id).Update("quota", toAfter).Error; err != nil {
			return err
		}

		metaBytes, _ := json.Marshal(map[string]any{
			"from_masked_email": MaskEmail(fromUser.Email),
			"from_display_name": fromUser.DisplayName,
			"to_masked_email":   MaskEmail(toUser.Email),
			"to_display_name":   toUser.DisplayName,
		})
		created = BotAuditLog{
			OpId:              GenerateBotOpId(),
			IdempotencyKey:    input.IdempotencyKey,
			BotId:             input.BotId,
			Protocol:          input.Protocol,
			ChatScene:         input.ChatScene,
			Action:            BotActionAdminTransfer,
			OperatorIdentity:  NormalizeBotIdentity(input.OperatorIdentity),
			TargetUserId:      fromUser.Id,
			TargetUsername:    fromUser.Username,
			PeerUserId:        toUser.Id,
			PeerUsername:      toUser.Username,
			DeltaQuota:        input.Quota,
			TargetBeforeQuota: int64(fromUser.Quota),
			TargetAfterQuota:  int64(fromAfter),
			PeerBeforeQuota:   int64(toUser.Quota),
			PeerAfterQuota:    int64(toAfter),
			Reason:            strings.TrimSpace(input.Reason),
			MetaJSON:          string(metaBytes),
			Status:            BotAuditStatusApplied,
			CreatedAt:         time.Now().Unix(),
		}
		return tx.Create(&created).Error
	})
	if err != nil {
		return nil, false, err
	}
	if !idempotentHit {
		_ = cacheIncrUserQuota(created.TargetUserId, -input.Quota)
		_ = cacheIncrUserQuota(created.PeerUserId, input.Quota)
		RecordLog(created.TargetUserId, LogTypeManage, common.NewMessage("Bot transfer out {{quota}} to UID #{{peer_id}} (op {{op_id}})", map[string]any{
			"quota":   logger.FormatQuota(int(input.Quota)),
			"peer_id": created.PeerUserId,
			"op_id":   created.OpId,
		}))
		RecordLog(created.PeerUserId, LogTypeManage, common.NewMessage("Bot transfer in {{quota}} from UID #{{target_id}} (op {{op_id}})", map[string]any{
			"quota":     logger.FormatQuota(int(input.Quota)),
			"target_id": created.TargetUserId,
			"op_id":     created.OpId,
		}))
	}
	return &created, idempotentHit, nil
}

// ---------------- One-Time Bind Token & Cross-Protocol Account Binding ----------------

const bindTokenAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func generateReadableBindToken() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	chars := make([]byte, 8)
	for i, b := range buf {
		chars[i] = bindTokenAlphabet[int(b)%len(bindTokenAlphabet)]
	}
	return fmt.Sprintf("ST-%s-%s", string(chars[:4]), string(chars[4:])), nil
}

func hashBindToken(token string) string {
	norm := strings.ToUpper(strings.TrimSpace(token))
	sum := sha256.Sum256([]byte("botops-bind-v1:" + norm))
	return hex.EncodeToString(sum[:])
}

type BotBindTokenResult struct {
	Token     string `json:"token"`
	Email     string `json:"masked_email"`
	ExpiresAt int64  `json:"expires_at"`
	TTLSec    int    `json:"ttl_seconds"`
}

// BotCreateBindToken issues a short-lived one-time bind token for the logged-in user.
func BotCreateBindToken(userId int) (*BotBindTokenResult, error) {
	cfg := GetBotOpsSettings()
	if !cfg.Enabled {
		return nil, ErrBotOpsDisabled
	}
	var user User
	if err := DB.First(&user, userId).Error; err != nil {
		return nil, err
	}
	if strings.TrimSpace(user.Email) == "" {
		return nil, ErrBotBindEmailRequired
	}

	plain, err := generateReadableBindToken()
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	expiresAt := now + int64(cfg.BindTokenTTLSeconds)
	tokenHash := hashBindToken(plain)

	err = DB.Transaction(func(tx *gorm.DB) error {
		// Invalidate any previous unused tokens for this user.
		if err := tx.Model(&BotBindToken{}).
			Where("user_id = ? AND used_at = 0", userId).
			Update("used_at", now).Error; err != nil {
			return err
		}
		rec := BotBindToken{
			UserId:    userId,
			Email:     strings.TrimSpace(user.Email),
			TokenHash: tokenHash,
			ExpiresAt: expiresAt,
			UsedAt:    0,
			CreatedAt: now,
		}
		return tx.Create(&rec).Error
	})
	if err != nil {
		return nil, err
	}
	return &BotBindTokenResult{
		Token:     plain,
		Email:     MaskEmail(user.Email),
		ExpiresAt: expiresAt,
		TTLSec:    cfg.BindTokenTTLSeconds,
	}, nil
}

type BotClaimBindInput struct {
	BotId          string
	Protocol       string // qq / napcat / snowluma / qbob
	PlatformUserId string
	Token          string
	OptionalEmail  string
}

type BotClaimBindResult struct {
	Binding     BotUserBinding `json:"binding"`
	UserId      int            `json:"user_id"`
	Username    string         `json:"username"`
	DisplayName string         `json:"display_name"`
	MaskedEmail string         `json:"masked_email"`
	Quota       int64          `json:"quota"`
	Amount      float64        `json:"amount"`
}

// BotClaimBindToken atomically consumes a one-time bind token and binds (protocol, platform_user_id) <-> user_id.
func BotClaimBindToken(input BotClaimBindInput) (*BotClaimBindResult, error) {
	cfg := GetBotOpsSettings()
	if !cfg.Enabled {
		return nil, ErrBotOpsDisabled
	}
	proto, err := NormalizeBindingProtocol(input.Protocol)
	if err != nil {
		return nil, err
	}
	platformId := strings.TrimSpace(input.PlatformUserId)
	tokenStr := strings.TrimSpace(input.Token)
	if platformId == "" || tokenStr == "" {
		return nil, fmt.Errorf("%w: platform_user_id and token are required", ErrBotInvalidInput)
	}
	tokenHash := hashBindToken(tokenStr)
	now := time.Now().Unix()

	var result BotClaimBindResult
	err = DB.Transaction(func(tx *gorm.DB) error {
		var tok BotBindToken
		if err := lockForUpdate(tx).Where("token_hash = ?", tokenHash).First(&tok).Error; err != nil {
			return ErrBotBindTokenInvalid
		}
		if tok.UsedAt != 0 || tok.ExpiresAt <= now {
			return ErrBotBindTokenInvalid
		}
		if optEmail := strings.TrimSpace(input.OptionalEmail); optEmail != "" {
			if !strings.EqualFold(optEmail, strings.TrimSpace(tok.Email)) {
				return ErrBotBindEmailMismatch
			}
		}

		// Ensure this platform account is not actively bound to a DIFFERENT site user.
		var platformExisting BotUserBinding
		if err := lockForUpdate(tx).
			Where("protocol = ? AND platform_user_id = ? AND status = ?", proto, platformId, BotBindingStatusActive).
			First(&platformExisting).Error; err == nil {
			if platformExisting.UserId != tok.UserId {
				return ErrBotBindAlreadyTaken
			}
		}

		// Check cooldown on this user + protocol slot (from prior rebind/unbind).
		var latestUserProto BotUserBinding
		if err := lockForUpdate(tx).
			Where("user_id = ? AND protocol = ?", tok.UserId, proto).
			Order("id DESC").
			First(&latestUserProto).Error; err == nil {
			if latestUserProto.Status == BotBindingStatusActive && latestUserProto.PlatformUserId == platformId {
				// Re-claiming same pair: just consume token and return existing binding.
				if err := tx.Model(&BotBindToken{}).Where("id = ? AND used_at = 0", tok.Id).Update("used_at", now).Error; err != nil {
					return err
				}
				var u User
				if err := tx.First(&u, tok.UserId).Error; err != nil {
					return err
				}
				result = BotClaimBindResult{
					Binding:     latestUserProto,
					UserId:      u.Id,
					Username:    u.Username,
					DisplayName: u.DisplayName,
					MaskedEmail: MaskEmail(u.Email),
					Quota:       int64(u.Quota),
					Amount:      BotQuotaToAmount(int64(u.Quota)),
				}
				return nil
			}
			if latestUserProto.RebindCooldownUntil > now {
				return fmt.Errorf("%w: next rebind available after %s",
					ErrBotBindCooldownActive,
					time.Unix(latestUserProto.RebindCooldownUntil, 0).In(botOpsShanghaiLoc).Format("2006-01-02 15:04"),
				)
			}
			if latestUserProto.Status == BotBindingStatusActive {
				if err := tx.Model(&BotUserBinding{}).Where("id = ?", latestUserProto.Id).Updates(map[string]any{
					"status":     BotBindingStatusUnbound,
					"unbound_at": now,
					"updated_at": now,
				}).Error; err != nil {
					return err
				}
			}
		}

		// Atomically mark token as consumed.
		res := tx.Model(&BotBindToken{}).Where("id = ? AND used_at = 0", tok.Id).Update("used_at", now)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrBotBindTokenInvalid
		}

		cooldownUntil := now + int64(cfg.RebindCooldownDays)*86400
		binding := BotUserBinding{
			UserId:              tok.UserId,
			Protocol:            proto,
			PlatformUserId:      platformId,
			Status:              BotBindingStatusActive,
			BoundAt:             now,
			UnboundAt:           0,
			RebindCooldownUntil: cooldownUntil,
			BoundByBotId:        input.BotId,
			UpdatedAt:           now,
		}
		if err := tx.Create(&binding).Error; err != nil {
			return err
		}

		var u User
		if err := tx.First(&u, tok.UserId).Error; err != nil {
			return err
		}
		result = BotClaimBindResult{
			Binding:     binding,
			UserId:      u.Id,
			Username:    u.Username,
			DisplayName: u.DisplayName,
			MaskedEmail: MaskEmail(u.Email),
			Quota:       int64(u.Quota),
			Amount:      BotQuotaToAmount(int64(u.Quota)),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

type BotAdminBindInput struct {
	BotId            string
	RawProtocol      string // qq / napcat / snowluma / qbob
	ChatScene        string
	OperatorIdentity string
	IdempotencyKey   string
	TargetUserId     int
	PlatformUserId   string
	ForceReplace     bool
	Reason           string
}

type BotAdminBindResult struct {
	Binding          BotUserBinding `json:"binding"`
	AuditLog         *BotAuditLog   `json:"audit_log,omitempty"`
	OpId             string         `json:"op_id,omitempty"`
	UserId           int            `json:"user_id"`
	Username         string         `json:"username"`
	DisplayName      string         `json:"display_name"`
	MaskedEmail      string         `json:"masked_email"`
	Protocol         string         `json:"protocol"`
	MaskedPlatformId string         `json:"masked_platform_id"`
	AlreadyBound     bool           `json:"already_bound"`
	ReplacedCount    int            `json:"replaced_count"`
}

// BotAdminDirectBind allows a whitelisted Bot admin to bind a group member's QQ/Qbob ID directly to a site user.
func BotAdminDirectBind(input BotAdminBindInput) (*BotAdminBindResult, bool, error) {
	cfg := GetBotOpsSettings()
	if !cfg.Enabled {
		return nil, false, ErrBotOpsDisabled
	}
	proto, err := NormalizeBindingProtocol(input.RawProtocol)
	if err != nil {
		return nil, false, err
	}
	platformId := strings.TrimSpace(input.PlatformUserId)
	if input.TargetUserId <= 0 || platformId == "" || strings.TrimSpace(input.IdempotencyKey) == "" {
		return nil, false, fmt.Errorf("%w: target_user_id, platform_user_id and idempotency_key are required", ErrBotInvalidInput)
	}

	// Fast idempotency check
	var existingAudit BotAuditLog
	if err := DB.Where("idempotency_key = ?", input.IdempotencyKey).First(&existingAudit).Error; err == nil {
		var u User
		_ = DB.First(&u, existingAudit.TargetUserId).Error
		var b BotUserBinding
		_ = DB.Where("user_id = ? AND protocol = ? AND platform_user_id = ?", existingAudit.TargetUserId, proto, platformId).
			Order("id DESC").First(&b).Error
		return &BotAdminBindResult{
			Binding:          b,
			AuditLog:         &existingAudit,
			OpId:             existingAudit.OpId,
			UserId:           existingAudit.TargetUserId,
			Username:         existingAudit.TargetUsername,
			DisplayName:      u.DisplayName,
			MaskedEmail:      MaskEmail(u.Email),
			Protocol:         proto,
			MaskedPlatformId: MaskPlatformId(platformId),
		}, true, nil
	}

	now := time.Now().Unix()
	var res BotAdminBindResult
	var idempotentHit bool
	err = DB.Transaction(func(tx *gorm.DB) error {
		var dup BotAuditLog
		if err := tx.Where("idempotency_key = ?", input.IdempotencyKey).First(&dup).Error; err == nil {
			var u User
			_ = tx.First(&u, dup.TargetUserId).Error
			res = BotAdminBindResult{
				AuditLog:         &dup,
				OpId:             dup.OpId,
				UserId:           dup.TargetUserId,
				Username:         dup.TargetUsername,
				DisplayName:      u.DisplayName,
				MaskedEmail:      MaskEmail(u.Email),
				Protocol:         proto,
				MaskedPlatformId: MaskPlatformId(platformId),
			}
			idempotentHit = true
			return nil
		}

		var targetUser User
		if err := lockForUpdate(tx).First(&targetUser, input.TargetUserId).Error; err != nil {
			return err
		}

		replacedCount := 0

		// 1. Check if this platform account is already bound to another (or same) site user.
		var platformExisting BotUserBinding
		if err := lockForUpdate(tx).
			Where("protocol = ? AND platform_user_id = ? AND status = ?", proto, platformId, BotBindingStatusActive).
			First(&platformExisting).Error; err == nil {
			if platformExisting.UserId == targetUser.Id {
				res = BotAdminBindResult{
					Binding:          platformExisting,
					UserId:           targetUser.Id,
					Username:         targetUser.Username,
					DisplayName:      targetUser.DisplayName,
					MaskedEmail:      MaskEmail(targetUser.Email),
					Protocol:         proto,
					MaskedPlatformId: MaskPlatformId(platformId),
					AlreadyBound:     true,
				}
				return nil
			}
			if !input.ForceReplace {
				var oldUser User
				_ = tx.First(&oldUser, platformExisting.UserId).Error
				return fmt.Errorf("%w: 该 %s 账号（%s）已绑定到 UID #%d（%s）；如需覆盖旧绑定请明确指示「强制覆盖」",
					ErrBotBindAlreadyTaken, strings.ToUpper(proto), MaskPlatformId(platformId), platformExisting.UserId, oldUser.Username)
			}
			if err := tx.Model(&BotUserBinding{}).Where("id = ?", platformExisting.Id).Updates(map[string]any{
				"status":                BotBindingStatusUnbound,
				"unbound_at":            now,
				"rebind_cooldown_until": 0,
				"updated_at":            now,
			}).Error; err != nil {
				return err
			}
			replacedCount++
		}

		// 2. Check if target site user already has another platform account on this protocol slot.
		var userSlotExisting BotUserBinding
		if err := lockForUpdate(tx).
			Where("user_id = ? AND protocol = ? AND status = ?", targetUser.Id, proto, BotBindingStatusActive).
			First(&userSlotExisting).Error; err == nil {
			if userSlotExisting.PlatformUserId != platformId {
				if !input.ForceReplace {
					return fmt.Errorf("%w: 站点用户 UID #%d（%s）的 %s 槽位已绑定 %s；如需替换请明确指示「强制覆盖」",
						ErrBotBindSlotOccupied, targetUser.Id, targetUser.Username, strings.ToUpper(proto), MaskPlatformId(userSlotExisting.PlatformUserId))
				}
				if err := tx.Model(&BotUserBinding{}).Where("id = ?", userSlotExisting.Id).Updates(map[string]any{
					"status":                BotBindingStatusUnbound,
					"unbound_at":            now,
					"rebind_cooldown_until": 0,
					"updated_at":            now,
				}).Error; err != nil {
					return err
				}
				replacedCount++
			}
		}

		cooldownUntil := now + int64(cfg.RebindCooldownDays)*86400
		binding := BotUserBinding{
			UserId:              targetUser.Id,
			Protocol:            proto,
			PlatformUserId:      platformId,
			Status:              BotBindingStatusActive,
			BoundAt:             now,
			UnboundAt:           0,
			RebindCooldownUntil: cooldownUntil,
			BoundByBotId:        input.BotId,
			UpdatedAt:           now,
		}
		if err := tx.Create(&binding).Error; err != nil {
			return err
		}

		reason := strings.TrimSpace(input.Reason)
		if reason == "" {
			if input.ForceReplace && replacedCount > 0 {
				reason = "管理员代绑（强制覆盖旧绑定）"
			} else {
				reason = "管理员群内代绑"
			}
		}
		metaBytes, _ := json.Marshal(map[string]any{
			"binding_id":         binding.Id,
			"binding_protocol":   proto,
			"masked_platform_id": MaskPlatformId(platformId),
			"masked_email":       MaskEmail(targetUser.Email),
			"display_name":       targetUser.DisplayName,
			"force_replace":      input.ForceReplace,
			"replaced_count":     replacedCount,
		})
		rawProto := strings.TrimSpace(input.RawProtocol)
		if rawProto == "" {
			rawProto = proto
		}
		audit := BotAuditLog{
			OpId:              GenerateBotOpId(),
			IdempotencyKey:    input.IdempotencyKey,
			BotId:             input.BotId,
			Protocol:          rawProto,
			ChatScene:         input.ChatScene,
			Action:            BotActionAdminBind,
			OperatorIdentity:  NormalizeBotIdentity(input.OperatorIdentity),
			TargetUserId:      targetUser.Id,
			TargetUsername:    targetUser.Username,
			DeltaQuota:        0,
			TargetBeforeQuota: int64(targetUser.Quota),
			TargetAfterQuota:  int64(targetUser.Quota),
			Reason:            reason,
			MetaJSON:          string(metaBytes),
			Status:            BotAuditStatusApplied,
			CreatedAt:         now,
		}
		if err := tx.Create(&audit).Error; err != nil {
			return err
		}

		res = BotAdminBindResult{
			Binding:          binding,
			AuditLog:         &audit,
			OpId:             audit.OpId,
			UserId:           targetUser.Id,
			Username:         targetUser.Username,
			DisplayName:      targetUser.DisplayName,
			MaskedEmail:      MaskEmail(targetUser.Email),
			Protocol:         proto,
			MaskedPlatformId: MaskPlatformId(platformId),
			ReplacedCount:    replacedCount,
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	if !idempotentHit && !res.AlreadyBound && res.AuditLog != nil {
		RecordLog(res.UserId, LogTypeManage, common.NewMessage("Bot admin bound {{protocol}}:{{masked_id}} (op {{op_id}}, operator {{operator}}, reason: {{reason}})", map[string]any{
			"protocol":  res.Protocol,
			"masked_id": res.MaskedPlatformId,
			"op_id":     res.OpId,
			"operator":  res.AuditLog.OperatorIdentity,
			"reason":    res.AuditLog.Reason,
		}))
	}
	return &res, idempotentHit, nil
}

// BotUnbindByUser unbinds a protocol slot for a site user. If forceAdmin is true, clears cooldown so user can rebind immediately.
func BotUnbindByUser(userId int, protocol string, forceAdmin bool) error {
	proto, err := NormalizeBindingProtocol(protocol)
	if err != nil {
		return err
	}
	cfg := GetBotOpsSettings()
	now := time.Now().Unix()
	cooldownUntil := now + int64(cfg.RebindCooldownDays)*86400
	if forceAdmin {
		cooldownUntil = 0
	}
	res := DB.Model(&BotUserBinding{}).
		Where("user_id = ? AND protocol = ? AND status = ?", userId, proto, BotBindingStatusActive).
		Updates(map[string]any{
			"status":                BotBindingStatusUnbound,
			"unbound_at":            now,
			"rebind_cooldown_until": cooldownUntil,
			"updated_at":            now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrBotNotBound
	}
	return nil
}

// BotUnbindByPlatform unbinds by (protocol, platform_user_id) from chat side.
func BotUnbindByPlatform(protocol, platformUserId string) error {
	proto, err := NormalizeBindingProtocol(protocol)
	if err != nil {
		return err
	}
	var b BotUserBinding
	if err := DB.Where("protocol = ? AND platform_user_id = ? AND status = ?", proto, strings.TrimSpace(platformUserId), BotBindingStatusActive).
		First(&b).Error; err != nil {
		return ErrBotNotBound
	}
	return BotUnbindByUser(b.UserId, proto, false)
}

// BotForceUnbindById lets an admin unbind a specific binding row without cooldown.
func BotForceUnbindById(bindingId int) (*BotUserBinding, error) {
	var b BotUserBinding
	if err := DB.First(&b, bindingId).Error; err != nil {
		return nil, ErrBotNotBound
	}
	now := time.Now().Unix()
	if err := DB.Model(&b).Updates(map[string]any{
		"status":                BotBindingStatusUnbound,
		"unbound_at":            now,
		"rebind_cooldown_until": 0,
		"updated_at":            now,
	}).Error; err != nil {
		return nil, err
	}
	b.Status = BotBindingStatusUnbound
	b.UnboundAt = now
	b.RebindCooldownUntil = 0
	return &b, nil
}

// BotGetActiveBindingByPlatform resolves active binding + user by platform identity.
func BotGetActiveBindingByPlatform(protocol, platformUserId string) (*BotUserBinding, *User, error) {
	proto, err := NormalizeBindingProtocol(protocol)
	if err != nil {
		return nil, nil, err
	}
	var binding BotUserBinding
	if err := DB.Where("protocol = ? AND platform_user_id = ? AND status = ?", proto, strings.TrimSpace(platformUserId), BotBindingStatusActive).
		First(&binding).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, ErrBotNotBound
		}
		return nil, nil, err
	}
	var user User
	if err := DB.First(&user, binding.UserId).Error; err != nil {
		return nil, nil, err
	}
	return &binding, &user, nil
}

type BotUserBindingSlotView struct {
	Protocol            string `json:"protocol"`
	Bound               bool   `json:"bound"`
	BindingId           int    `json:"binding_id,omitempty"`
	MaskedPlatformId    string `json:"masked_platform_id,omitempty"`
	PlatformUserId      string `json:"platform_user_id,omitempty"`
	BoundAt             int64  `json:"bound_at,omitempty"`
	RebindCooldownUntil int64  `json:"rebind_cooldown_until,omitempty"`
}

// BotGetUserBindingSlots returns both qq and qbob binding statuses for a site user.
func BotGetUserBindingSlots(userId int) ([]BotUserBindingSlotView, error) {
	slots := []string{BotProtocolQQ, BotProtocolQbob}
	out := make([]BotUserBindingSlotView, 0, len(slots))
	for _, proto := range slots {
		view := BotUserBindingSlotView{Protocol: proto}
		var active BotUserBinding
		if err := DB.Where("user_id = ? AND protocol = ? AND status = ?", userId, proto, BotBindingStatusActive).
			First(&active).Error; err == nil {
			view.Bound = true
			view.BindingId = active.Id
			view.MaskedPlatformId = MaskPlatformId(active.PlatformUserId)
			view.PlatformUserId = active.PlatformUserId
			view.BoundAt = active.BoundAt
			view.RebindCooldownUntil = active.RebindCooldownUntil
		} else {
			var latest BotUserBinding
			if err := DB.Where("user_id = ? AND protocol = ?", userId, proto).Order("id DESC").First(&latest).Error; err == nil {
				view.RebindCooldownUntil = latest.RebindCooldownUntil
			}
		}
		out = append(out, view)
	}
	return out, nil
}

// ---------------- Group Check-in (Shared Daily Cooldown with Web Checkin) ----------------

type BotGroupCheckinInput struct {
	BotId          string
	RawProtocol    string
	ChatScene      string
	PlatformUserId string
	IdempotencyKey string
}

type BotGroupCheckinResult struct {
	AuditLog     BotAuditLog `json:"audit_log"`
	CheckinDate  string      `json:"checkin_date"`
	QuotaAwarded int64       `json:"quota_awarded"`
	Amount       float64     `json:"amount"`
	AfterQuota   int64       `json:"after_quota"`
	AfterAmount  float64     `json:"after_amount"`
	MonthCount   int64       `json:"month_count"`
}

// BotGroupCheckin performs group check-in sharing the exact checkins(user_id, checkin_date) table with web check-in.
func BotGroupCheckin(input BotGroupCheckinInput) (*BotGroupCheckinResult, bool, error) {
	cfg := GetBotOpsSettings()
	if !cfg.Enabled {
		return nil, false, ErrBotOpsDisabled
	}
	if strings.TrimSpace(input.IdempotencyKey) == "" {
		return nil, false, ErrBotInvalidInput
	}
	proto, err := NormalizeBindingProtocol(input.RawProtocol)
	if err != nil {
		return nil, false, err
	}

	var existing BotAuditLog
	if err := DB.Where("idempotency_key = ?", input.IdempotencyKey).First(&existing).Error; err == nil {
		return &BotGroupCheckinResult{
			AuditLog:     existing,
			CheckinDate:  BotOpsTodayDate(),
			QuotaAwarded: existing.DeltaQuota,
			Amount:       BotQuotaToAmount(existing.DeltaQuota),
			AfterQuota:   existing.TargetAfterQuota,
			AfterAmount:  BotQuotaToAmount(existing.TargetAfterQuota),
		}, true, nil
	}

	_, boundUser, err := BotGetActiveBindingByPlatform(proto, input.PlatformUserId)
	if err != nil {
		return nil, false, err
	}

	minQ, maxQ := cfg.GroupCheckinMinQuota, cfg.GroupCheckinMaxQuota
	if cfg.GroupCheckinFollowSite {
		siteCfg := operation_setting.GetCheckinSetting()
		if siteCfg != nil && siteCfg.MaxQuota > 0 {
			minQ = int64(siteCfg.MinQuota)
			maxQ = int64(siteCfg.MaxQuota)
		}
	}
	if minQ < 0 {
		minQ = 0
	}
	if maxQ < minQ {
		maxQ = minQ
	}
	awarded, err := secureRandomCentQuotaRange(minQ, maxQ)
	if err != nil {
		return nil, false, err
	}

	today := BotOpsTodayDate()
	monthPrefix := today[:7] + "%"
	var createdAudit BotAuditLog
	var monthCount int64
	var idempotentHit bool

	err = DB.Transaction(func(tx *gorm.DB) error {
		var dup BotAuditLog
		if err := tx.Where("idempotency_key = ?", input.IdempotencyKey).First(&dup).Error; err == nil {
			createdAudit = dup
			idempotentHit = true
			return nil
		}

		// Lock user first, then check shared checkins table.
		var user User
		if err := lockForUpdate(tx).First(&user, boundUser.Id).Error; err != nil {
			return err
		}

		var existingCheckinCount int64
		if err := tx.Model(&Checkin{}).
			Where("user_id = ? AND checkin_date = ?", user.Id, today).
			Count(&existingCheckinCount).Error; err != nil {
			return err
		}
		if existingCheckinCount > 0 {
			return ErrBotAlreadyCheckedIn
		}

		checkinRec := Checkin{
			UserId:       user.Id,
			CheckinDate:  today,
			QuotaAwarded: int(awarded),
			CreatedAt:    time.Now().Unix(),
		}
		if err := tx.Create(&checkinRec).Error; err != nil {
			return ErrBotAlreadyCheckedIn
		}

		afterQuota, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(user.Quota)).Add(decimal.NewFromInt(awarded)))
		if err != nil {
			return ErrWalletQuotaLimitExceeded
		}
		if err := tx.Model(&User{}).Where("id = ?", user.Id).Update("quota", afterQuota).Error; err != nil {
			return err
		}

		metaBytes, _ := json.Marshal(map[string]any{
			"checkin_id":   checkinRec.Id,
			"checkin_date": today,
			"masked_email": MaskEmail(user.Email),
		})
		createdAudit = BotAuditLog{
			OpId:              GenerateBotOpId(),
			IdempotencyKey:    input.IdempotencyKey,
			BotId:             input.BotId,
			Protocol:          input.RawProtocol,
			ChatScene:         input.ChatScene,
			Action:            BotActionGroupCheckin,
			OperatorIdentity:  proto + ":" + strings.TrimSpace(input.PlatformUserId),
			TargetUserId:      user.Id,
			TargetUsername:    user.Username,
			DeltaQuota:        awarded,
			TargetBeforeQuota: int64(user.Quota),
			TargetAfterQuota:  int64(afterQuota),
			Reason:            fmt.Sprintf("群聊签到 (%s)", today),
			MetaJSON:          string(metaBytes),
			Status:            BotAuditStatusApplied,
			CreatedAt:         time.Now().Unix(),
		}
		if err := tx.Create(&createdAudit).Error; err != nil {
			return err
		}

		_ = tx.Model(&Checkin{}).
			Where("user_id = ? AND checkin_date LIKE ?", user.Id, monthPrefix).
			Count(&monthCount).Error
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	if !idempotentHit {
		_ = cacheIncrUserQuota(createdAudit.TargetUserId, awarded)
		RecordLog(createdAudit.TargetUserId, LogTypeSystem, common.NewMessage("Group check-in, received {{quota}} (op {{op_id}})", map[string]any{
			"quota": logger.FormatQuota(int(awarded)),
			"op_id": createdAudit.OpId,
		}))
	}
	return &BotGroupCheckinResult{
		AuditLog:     createdAudit,
		CheckinDate:  today,
		QuotaAwarded: createdAudit.DeltaQuota,
		Amount:       BotQuotaToAmount(createdAudit.DeltaQuota),
		AfterQuota:   createdAudit.TargetAfterQuota,
		AfterAmount:  BotQuotaToAmount(createdAudit.TargetAfterQuota),
		MonthCount:   monthCount,
	}, idempotentHit, nil
}

// ---------------- Random Reward Drop (3-Tier Hard Quota Gate) ----------------

type BotRandomDropError struct {
	Code    string
	Message string
}

func (e *BotRandomDropError) Error() string {
	return e.Message
}

type BotRandomDropInput struct {
	BotClient            *BotClient
	RawProtocol          string
	ChatScene            string
	PlatformUserId       string
	IdempotencyKey       string
	Reason               string
	PluginRemainingQuota int64 // remaining local daily quota from NA plugin; <= 0 means no extra tightening if PluginCapEnabled is false
	HasPluginCap         bool
}

type BotRandomDropResult struct {
	AuditLog              BotAuditLog `json:"audit_log"`
	QuotaAwarded          int64       `json:"quota_awarded"`
	Amount                float64     `json:"amount"`
	AfterQuota            int64       `json:"after_quota"`
	AfterAmount           float64     `json:"after_amount"`
	GlobalRemainingQuota  int64       `json:"global_remaining_quota"`
	BotRemainingQuota     int64       `json:"bot_remaining_quota"`
	UserDropsToday        int         `json:"user_drops_today"`
	UserDailyMaxCount     int         `json:"user_daily_max_count"`
}

func getOrCreateDropStatForUpdate(tx *gorm.DB, statDate, scopeType, scopeKey string) (*BotDropDailyStat, error) {
	rec := BotDropDailyStat{
		StatDate:  statDate,
		ScopeType: scopeType,
		ScopeKey:  scopeKey,
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rec).Error; err != nil {
		return nil, err
	}
	var locked BotDropDailyStat
	if err := lockForUpdate(tx).
		Where("stat_date = ? AND scope_type = ? AND scope_key = ?", statDate, scopeType, scopeKey).
		First(&locked).Error; err != nil {
		return nil, err
	}
	return &locked, nil
}

// BotRandomDrop executes a server-controlled random drop enforcing:
// effective_remaining = min(global_cap - global_used, bot_cap - bot_used, plugin_remaining_cap).
func BotRandomDrop(input BotRandomDropInput) (*BotRandomDropResult, bool, error) {
	cfg := GetBotOpsSettings()
	if !cfg.Enabled {
		return nil, false, ErrBotOpsDisabled
	}
	if input.BotClient == nil || strings.TrimSpace(input.IdempotencyKey) == "" {
		return nil, false, ErrBotInvalidInput
	}
	proto, err := NormalizeBindingProtocol(input.RawProtocol)
	if err != nil {
		return nil, false, err
	}

	var existing BotAuditLog
	if err := DB.Where("idempotency_key = ?", input.IdempotencyKey).First(&existing).Error; err == nil {
		return &BotRandomDropResult{
			AuditLog:          existing,
			QuotaAwarded:      existing.DeltaQuota,
			Amount:            BotQuotaToAmount(existing.DeltaQuota),
			AfterQuota:        existing.TargetAfterQuota,
			AfterAmount:       BotQuotaToAmount(existing.TargetAfterQuota),
			UserDailyMaxCount: cfg.DropUserDailyMaxCount,
		}, true, nil
	}

	_, boundUser, err := BotGetActiveBindingByPlatform(proto, input.PlatformUserId)
	if err != nil {
		if errors.Is(err, ErrBotNotBound) {
			return nil, false, &BotRandomDropError{Code: "not_bound", Message: "user has not bound a site account"}
		}
		return nil, false, err
	}

	today := BotOpsTodayDate()
	now := time.Now().Unix()
	var res BotRandomDropResult
	var idempotentHit bool

	err = DB.Transaction(func(tx *gorm.DB) error {
		var dup BotAuditLog
		if err := tx.Where("idempotency_key = ?", input.IdempotencyKey).First(&dup).Error; err == nil {
			res = BotRandomDropResult{
				AuditLog:          dup,
				QuotaAwarded:      dup.DeltaQuota,
				Amount:            BotQuotaToAmount(dup.DeltaQuota),
				AfterQuota:        dup.TargetAfterQuota,
				AfterAmount:       BotQuotaToAmount(dup.TargetAfterQuota),
				UserDailyMaxCount: cfg.DropUserDailyMaxCount,
			}
			idempotentHit = true
			return nil
		}

		// Consistent locking order: global -> bot -> group -> user -> users row
		globalStat, err := getOrCreateDropStatForUpdate(tx, today, "global", "all")
		if err != nil {
			return err
		}
		botStat, err := getOrCreateDropStatForUpdate(tx, today, "bot", input.BotClient.BotId)
		if err != nil {
			return err
		}
		var groupStat *BotDropDailyStat
		if scene := strings.TrimSpace(input.ChatScene); scene != "" {
			groupStat, err = getOrCreateDropStatForUpdate(tx, today, "group", scene)
			if err != nil {
				return err
			}
		}
		userStat, err := getOrCreateDropStatForUpdate(tx, today, "user", strconv.Itoa(boundUser.Id))
		if err != nil {
			return err
		}

		// 1. User daily count & cooldown
		if userStat.DropCount >= cfg.DropUserDailyMaxCount {
			return &BotRandomDropError{Code: "user_limit_reached", Message: "user has reached today's random drop limit"}
		}
		if cfg.DropUserCooldownSec > 0 && userStat.LastDropAt > 0 && now-userStat.LastDropAt < cfg.DropUserCooldownSec {
			return &BotRandomDropError{Code: "user_cooldown", Message: "user random drop cooldown active"}
		}
		// 2. Group cooldown
		if groupStat != nil && cfg.DropGroupCooldownSec > 0 && groupStat.LastDropAt > 0 && now-groupStat.LastDropAt < cfg.DropGroupCooldownSec {
			return &BotRandomDropError{Code: "group_cooldown", Message: "group random drop cooldown active"}
		}

		// 3. 3-tier daily quota cap calculation
		globalRemaining := cfg.GlobalDailyDropQuota - globalStat.UsedQuota
		if globalRemaining < 0 {
			globalRemaining = 0
		}
		effectiveRemaining := globalRemaining

		botCap := input.BotClient.DailyDropQuotaLimit
		var botRemaining int64 = globalRemaining
		if botCap > 0 {
			botRemaining = botCap - botStat.UsedQuota
			if botRemaining < 0 {
				botRemaining = 0
			}
			if botRemaining < effectiveRemaining {
				effectiveRemaining = botRemaining
			}
		}

		if input.HasPluginCap {
			pluginRem := input.PluginRemainingQuota
			if pluginRem < 0 {
				pluginRem = 0
			}
			if pluginRem < effectiveRemaining {
				effectiveRemaining = pluginRem
			}
		}

		if effectiveRemaining < cfg.DropMinQuota {
			return &BotRandomDropError{Code: "daily_quota_exhausted", Message: "daily random drop quota exhausted"}
		}

		upper := cfg.DropMaxQuota
		if effectiveRemaining < upper {
			upper = effectiveRemaining
		}
		awarded, err := secureRandomCentQuotaRange(cfg.DropMinQuota, upper)
		if err != nil {
			return err
		}

		var user User
		if err := lockForUpdate(tx).First(&user, boundUser.Id).Error; err != nil {
			return err
		}
		afterQuota, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(user.Quota)).Add(decimal.NewFromInt(awarded)))
		if err != nil {
			return ErrWalletQuotaLimitExceeded
		}
		if err := tx.Model(&User{}).Where("id = ?", user.Id).Update("quota", afterQuota).Error; err != nil {
			return err
		}

		updateStat := func(s *BotDropDailyStat) error {
			return tx.Model(&BotDropDailyStat{}).Where("id = ?", s.Id).Updates(map[string]any{
				"used_quota":   s.UsedQuota + awarded,
				"drop_count":   s.DropCount + 1,
				"last_drop_at": now,
			}).Error
		}
		if err := updateStat(globalStat); err != nil {
			return err
		}
		if err := updateStat(botStat); err != nil {
			return err
		}
		if err := updateStat(userStat); err != nil {
			return err
		}
		if groupStat != nil {
			if err := updateStat(groupStat); err != nil {
				return err
			}
		}

		metaBytes, _ := json.Marshal(map[string]any{
			"stat_date":    today,
			"masked_email": MaskEmail(user.Email),
			"chat_scene":   input.ChatScene,
		})
		reason := strings.TrimSpace(input.Reason)
		if reason == "" {
			reason = "群聊互动随机掉落"
		}
		audit := BotAuditLog{
			OpId:              GenerateBotOpId(),
			IdempotencyKey:    input.IdempotencyKey,
			BotId:             input.BotClient.BotId,
			Protocol:          input.RawProtocol,
			ChatScene:         input.ChatScene,
			Action:            BotActionRandomDrop,
			OperatorIdentity:  proto + ":" + strings.TrimSpace(input.PlatformUserId),
			TargetUserId:      user.Id,
			TargetUsername:    user.Username,
			DeltaQuota:        awarded,
			TargetBeforeQuota: int64(user.Quota),
			TargetAfterQuota:  int64(afterQuota),
			Reason:            reason,
			MetaJSON:          string(metaBytes),
			Status:            BotAuditStatusApplied,
			CreatedAt:         now,
		}
		if err := tx.Create(&audit).Error; err != nil {
			return err
		}

		newGlobalRem := globalRemaining - awarded
		newBotRem := botRemaining - awarded
		if newBotRem > newGlobalRem {
			newBotRem = newGlobalRem
		}
		res = BotRandomDropResult{
			AuditLog:             audit,
			QuotaAwarded:         awarded,
			Amount:               BotQuotaToAmount(awarded),
			AfterQuota:           int64(afterQuota),
			AfterAmount:          BotQuotaToAmount(int64(afterQuota)),
			GlobalRemainingQuota: newGlobalRem,
			BotRemainingQuota:    newBotRem,
			UserDropsToday:       userStat.DropCount + 1,
			UserDailyMaxCount:    cfg.DropUserDailyMaxCount,
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	if !idempotentHit {
		_ = cacheIncrUserQuota(res.AuditLog.TargetUserId, res.QuotaAwarded)
		RecordLog(res.AuditLog.TargetUserId, LogTypeSystem, common.NewMessage("Group random reward drop {{quota}} (op {{op_id}}, reason: {{reason}})", map[string]any{
			"quota":  logger.FormatQuota(int(res.QuotaAwarded)),
			"op_id":  res.AuditLog.OpId,
			"reason": res.AuditLog.Reason,
		}))
	}
	return &res, idempotentHit, nil
}

// ---------------- Forced-Negative Atomic Rollback (撤销) ----------------

type BotRevertPreview struct {
	OpId                     string  `json:"op_id"`
	Action                   string  `json:"action"`
	Status                   string  `json:"status"`
	CanRevert                bool    `json:"can_revert"`
	DeltaQuota               int64   `json:"delta_quota"`
	DeltaAmount              float64 `json:"delta_amount"`
	TargetUserId             int     `json:"target_user_id"`
	TargetUsername           string  `json:"target_username"`
	TargetCurrentQuota       int64   `json:"target_current_quota"`
	TargetCurrentAmount      float64 `json:"target_current_amount"`
	TargetProjectedQuota     int64   `json:"target_projected_quota"`
	TargetProjectedAmount    float64 `json:"target_projected_amount"`
	TargetWillBeNegative     bool    `json:"target_will_be_negative"`
	PeerUserId               int     `json:"peer_user_id,omitempty"`
	PeerUsername             string  `json:"peer_username,omitempty"`
	PeerCurrentQuota         int64   `json:"peer_current_quota,omitempty"`
	PeerCurrentAmount        float64 `json:"peer_current_amount,omitempty"`
	PeerProjectedQuota       int64   `json:"peer_projected_quota,omitempty"`
	PeerProjectedAmount      float64 `json:"peer_projected_amount,omitempty"`
	PeerWillBeNegative       bool    `json:"peer_will_be_negative"`
	IsSameDayRandomDrop      bool    `json:"is_same_day_random_drop"`
	IsGroupCheckin           bool    `json:"is_group_checkin"`
	IsAdminBind              bool    `json:"is_admin_bind"`
	BindingProtocol          string  `json:"binding_protocol,omitempty"`
	MaskedPlatformId         string  `json:"masked_platform_id,omitempty"`
}

func computeRevertDeltas(audit *BotAuditLog) (targetRevertDelta int64, peerRevertDelta int64) {
	switch audit.Action {
	case BotActionAdminTransfer:
		// Original: target (-Delta), peer (+Delta). Revert: target (+Delta), peer (-Delta).
		return audit.DeltaQuota, -audit.DeltaQuota
	case BotActionAdminBind:
		return 0, 0
	default:
		// Original: target (+DeltaQuota, where deduct has negative DeltaQuota). Revert: target (-DeltaQuota).
		return -audit.DeltaQuota, 0
	}
}

func BotPreviewRevert(opId string) (*BotRevertPreview, error) {
	var audit BotAuditLog
	if err := DB.Where("op_id = ?", strings.TrimSpace(opId)).First(&audit).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrBotAuditNotFound
		}
		return nil, err
	}
	var target User
	if err := DB.First(&target, audit.TargetUserId).Error; err != nil {
		return nil, err
	}
	tDelta, pDelta := computeRevertDeltas(&audit)
	tProj := int64(target.Quota) + tDelta
	preview := &BotRevertPreview{
		OpId:                  audit.OpId,
		Action:                audit.Action,
		Status:                audit.Status,
		CanRevert:             audit.Status == BotAuditStatusApplied,
		DeltaQuota:            audit.DeltaQuota,
		DeltaAmount:           BotQuotaToAmount(audit.DeltaQuota),
		TargetUserId:          target.Id,
		TargetUsername:        target.Username,
		TargetCurrentQuota:    int64(target.Quota),
		TargetCurrentAmount:   BotQuotaToAmount(int64(target.Quota)),
		TargetProjectedQuota:  tProj,
		TargetProjectedAmount: BotQuotaToAmount(tProj),
		TargetWillBeNegative:  tProj < 0,
		IsGroupCheckin:        audit.Action == BotActionGroupCheckin,
		IsAdminBind:           audit.Action == BotActionAdminBind,
	}
	if audit.Action == BotActionAdminBind {
		var meta map[string]any
		_ = json.Unmarshal([]byte(audit.MetaJSON), &meta)
		if p, ok := meta["binding_protocol"].(string); ok {
			preview.BindingProtocol = p
		}
		if mp, ok := meta["masked_platform_id"].(string); ok {
			preview.MaskedPlatformId = mp
		}
	}
	if audit.Action == BotActionRandomDrop {
		var meta map[string]any
		_ = json.Unmarshal([]byte(audit.MetaJSON), &meta)
		if d, ok := meta["stat_date"].(string); ok && d == BotOpsTodayDate() {
			preview.IsSameDayRandomDrop = true
		}
	}
	if audit.Action == BotActionAdminTransfer && audit.PeerUserId > 0 {
		var peer User
		if err := DB.First(&peer, audit.PeerUserId).Error; err == nil {
			pProj := int64(peer.Quota) + pDelta
			preview.PeerUserId = peer.Id
			preview.PeerUsername = peer.Username
			preview.PeerCurrentQuota = int64(peer.Quota)
			preview.PeerCurrentAmount = BotQuotaToAmount(int64(peer.Quota))
			preview.PeerProjectedQuota = pProj
			preview.PeerProjectedAmount = BotQuotaToAmount(pProj)
			preview.PeerWillBeNegative = pProj < 0
		}
	}
	return preview, nil
}

type BotRevertInput struct {
	OpId            string
	AdminUserId     int
	AdminUsername   string
	Reason          string
	RefundDailyDrop bool
	ResetCheckin    bool
}

// BotRevertAuditLog atomically reverses a Bot operation, always enforcing full reversal even into negative balance.
func BotRevertAuditLog(input BotRevertInput) (*BotAuditLog, error) {
	opId := strings.TrimSpace(input.OpId)
	if opId == "" {
		return nil, ErrBotInvalidInput
	}
	now := time.Now().Unix()

	var updated BotAuditLog
	var tDelta, pDelta int64
	var targetId, peerId int

	err := DB.Transaction(func(tx *gorm.DB) error {
		var audit BotAuditLog
		if err := lockForUpdate(tx).Where("op_id = ?", opId).First(&audit).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrBotAuditNotFound
			}
			return err
		}
		if audit.Status != BotAuditStatusApplied {
			return ErrBotAlreadyReverted
		}

		tDelta, pDelta = computeRevertDeltas(&audit)
		targetId = audit.TargetUserId
		peerId = audit.PeerUserId

		if audit.Action == BotActionAdminBind {
			var targetUser User
			if err := tx.First(&targetUser, targetId).Error; err == nil {
				audit.RevertTargetAfterQuota = int64(targetUser.Quota)
			}
			var meta map[string]any
			_ = json.Unmarshal([]byte(audit.MetaJSON), &meta)
			if rawBid, ok := meta["binding_id"].(float64); ok && int(rawBid) > 0 {
				_ = tx.Model(&BotUserBinding{}).
					Where("id = ? AND status = ?", int(rawBid), BotBindingStatusActive).
					Updates(map[string]any{
						"status":                BotBindingStatusUnbound,
						"unbound_at":            now,
						"rebind_cooldown_until": 0,
						"updated_at":            now,
					}).Error
			}
		} else if audit.Action == BotActionAdminTransfer && peerId > 0 {
			ids := []int{targetId, peerId}
			if ids[0] > ids[1] {
				ids[0], ids[1] = ids[1], ids[0]
			}
			var users []User
			if err := lockForUpdate(tx).Where("id IN ?", ids).Order("id ASC").Find(&users).Error; err != nil {
				return err
			}
			var targetUser, peerUser *User
			for i := range users {
				if users[i].Id == targetId {
					targetUser = &users[i]
				} else if users[i].Id == peerId {
					peerUser = &users[i]
				}
			}
			if targetUser == nil || peerUser == nil {
				return gorm.ErrRecordNotFound
			}
			tAfter, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(targetUser.Quota)).Add(decimal.NewFromInt(tDelta)))
			if err != nil {
				return ErrWalletQuotaLimitExceeded
			}
			pAfter, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(peerUser.Quota)).Add(decimal.NewFromInt(pDelta)))
			if err != nil {
				return ErrWalletQuotaLimitExceeded
			}
			if err := tx.Model(&User{}).Where("id = ?", targetUser.Id).Update("quota", tAfter).Error; err != nil {
				return err
			}
			if err := tx.Model(&User{}).Where("id = ?", peerUser.Id).Update("quota", pAfter).Error; err != nil {
				return err
			}
			audit.RevertTargetAfterQuota = int64(tAfter)
			audit.RevertPeerAfterQuota = int64(pAfter)
		} else {
			var targetUser User
			if err := lockForUpdate(tx).First(&targetUser, targetId).Error; err != nil {
				return err
			}
			tAfter, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(targetUser.Quota)).Add(decimal.NewFromInt(tDelta)))
			if err != nil {
				return ErrWalletQuotaLimitExceeded
			}
			if err := tx.Model(&User{}).Where("id = ?", targetUser.Id).Update("quota", tAfter).Error; err != nil {
				return err
			}
			audit.RevertTargetAfterQuota = int64(tAfter)
		}

		// Optional side-effect reversals
		var meta map[string]any
		_ = json.Unmarshal([]byte(audit.MetaJSON), &meta)

		if audit.Action == BotActionRandomDrop && input.RefundDailyDrop {
			if statDate, ok := meta["stat_date"].(string); ok && statDate == BotOpsTodayDate() {
				refundStat := func(scopeType, scopeKey string) {
					var s BotDropDailyStat
					if err := lockForUpdate(tx).Where("stat_date = ? AND scope_type = ? AND scope_key = ?", statDate, scopeType, scopeKey).First(&s).Error; err == nil {
						newUsed := s.UsedQuota - audit.DeltaQuota
						if newUsed < 0 {
							newUsed = 0
						}
						newCnt := s.DropCount - 1
						if newCnt < 0 {
							newCnt = 0
						}
						_ = tx.Model(&BotDropDailyStat{}).Where("id = ?", s.Id).Updates(map[string]any{
							"used_quota": newUsed,
							"drop_count": newCnt,
						}).Error
					}
				}
				refundStat("global", "all")
				refundStat("bot", audit.BotId)
				refundStat("user", strconv.Itoa(audit.TargetUserId))
			}
		}

		if audit.Action == BotActionGroupCheckin && input.ResetCheckin {
			if rawID, ok := meta["checkin_id"].(float64); ok && int(rawID) > 0 {
				_ = tx.Delete(&Checkin{}, int(rawID)).Error
			}
		}

		res := tx.Model(&BotAuditLog{}).
			Where("id = ? AND status = ?", audit.Id, BotAuditStatusApplied).
			Updates(map[string]any{
				"status":                    BotAuditStatusReverted,
				"reverted_at":               now,
				"reverted_by_admin_id":      input.AdminUserId,
				"reverted_by_username":      input.AdminUsername,
				"revert_reason":             strings.TrimSpace(input.Reason),
				"revert_target_after_quota": audit.RevertTargetAfterQuota,
				"revert_peer_after_quota":   audit.RevertPeerAfterQuota,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrBotAlreadyReverted
		}
		audit.Status = BotAuditStatusReverted
		audit.RevertedAt = now
		audit.RevertedByAdminId = input.AdminUserId
		audit.RevertedByUsername = input.AdminUsername
		audit.RevertReason = strings.TrimSpace(input.Reason)
		updated = audit
		return nil
	})
	if err != nil {
		return nil, err
	}

	if tDelta != 0 {
		_ = cacheIncrUserQuota(targetId, tDelta)
	}
	if peerId > 0 && pDelta != 0 {
		_ = cacheIncrUserQuota(peerId, pDelta)
	}
	RecordLog(targetId, LogTypeManage, common.NewMessage("Bot Audit Console reverted {{op_id}} (delta {{delta}}, admin {{admin}}, reason: {{reason}})", map[string]any{
		"op_id":  updated.OpId,
		"delta":  tDelta,
		"admin":  input.AdminUsername,
		"reason": updated.RevertReason,
	}))
	if peerId > 0 {
		RecordLog(peerId, LogTypeManage, common.NewMessage("Bot Audit Console reverted transfer {{op_id}} (delta {{delta}}, admin {{admin}})", map[string]any{
			"op_id": updated.OpId,
			"delta": pDelta,
			"admin": input.AdminUsername,
		}))
	}
	return &updated, nil
}

// ---------------- Queries for Bot Audit Console (智械审计台) ----------------

type BotAuditLogFilter struct {
	Page         int
	PageSize     int
	BotId        string
	Action       string
	Status       string
	TargetUserId int
	Keyword      string
}

func ListBotAuditLogs(filter BotAuditLogFilter) ([]*BotAuditLog, int64, error) {
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize < 1 || filter.PageSize > 100 {
		filter.PageSize = 20
	}
	q := DB.Model(&BotAuditLog{})
	if filter.BotId != "" {
		q = q.Where("bot_id = ?", filter.BotId)
	}
	if filter.Action != "" {
		q = q.Where("action = ?", filter.Action)
	}
	if filter.Status != "" {
		q = q.Where("status = ?", filter.Status)
	}
	if filter.TargetUserId > 0 {
		q = q.Where("target_user_id = ? OR peer_user_id = ?", filter.TargetUserId, filter.TargetUserId)
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := "%" + strings.ToLower(kw) + "%"
		q = q.Where("LOWER(op_id) LIKE ? OR LOWER(target_username) LIKE ? OR LOWER(peer_username) LIKE ? OR LOWER(reason) LIKE ? OR LOWER(operator_identity) LIKE ?", like, like, like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []*BotAuditLog
	if err := q.Order("id DESC").Offset((filter.Page - 1) * filter.PageSize).Limit(filter.PageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

type BotOpsOverview struct {
	TodayDate              string  `json:"today_date"`
	TodayRechargeQuota     int64   `json:"today_recharge_quota"`
	TodayRechargeAmount    float64 `json:"today_recharge_amount"`
	TodayDeductQuota       int64   `json:"today_deduct_quota"`
	TodayDeductAmount      float64 `json:"today_deduct_amount"`
	TodayTransferQuota     int64   `json:"today_transfer_quota"`
	TodayTransferAmount    float64 `json:"today_transfer_amount"`
	TodayCheckinQuota      int64   `json:"today_checkin_quota"`
	TodayCheckinAmount     float64 `json:"today_checkin_amount"`
	TodayCheckinCount      int64   `json:"today_checkin_count"`
	TodayDropUsedQuota     int64   `json:"today_drop_used_quota"`
	TodayDropUsedAmount    float64 `json:"today_drop_used_amount"`
	TodayDropCapQuota      int64   `json:"today_drop_cap_quota"`
	TodayDropCapAmount     float64 `json:"today_drop_cap_amount"`
	TodayDropRemaining     int64   `json:"today_drop_remaining_quota"`
	TodayDropRemainingAmt  float64 `json:"today_drop_remaining_amount"`
	TotalAppliedCount      int64   `json:"total_applied_count"`
	TotalRevertedCount     int64   `json:"total_reverted_count"`
	ActiveBindingsCount    int64   `json:"active_bindings_count"`
	EnabledBotClientsCount int64   `json:"enabled_bot_clients_count"`
}

func GetBotOpsOverview() (*BotOpsOverview, error) {
	cfg := GetBotOpsSettings()
	nowSH := BotOpsNowShanghai()
	today := nowSH.Format("2006-01-02")
	startOfDay := time.Date(nowSH.Year(), nowSH.Month(), nowSH.Day(), 0, 0, 0, 0, botOpsShanghaiLoc).Unix()

	ov := &BotOpsOverview{
		TodayDate:          today,
		TodayDropCapQuota:  cfg.GlobalDailyDropQuota,
		TodayDropCapAmount: BotQuotaToAmount(cfg.GlobalDailyDropQuota),
	}

	var todayLogs []BotAuditLog
	if err := DB.Where("created_at >= ? AND status = ?", startOfDay, BotAuditStatusApplied).Find(&todayLogs).Error; err != nil {
		return nil, err
	}
	for _, l := range todayLogs {
		switch l.Action {
		case BotActionAdminRecharge:
			ov.TodayRechargeQuota += l.DeltaQuota
		case BotActionAdminDeduct:
			ov.TodayDeductQuota += -l.DeltaQuota
		case BotActionAdminTransfer:
			ov.TodayTransferQuota += l.DeltaQuota
		case BotActionGroupCheckin:
			ov.TodayCheckinQuota += l.DeltaQuota
			ov.TodayCheckinCount++
		}
	}

	var globalStat BotDropDailyStat
	if err := DB.Where("stat_date = ? AND scope_type = ? AND scope_key = ?", today, "global", "all").First(&globalStat).Error; err == nil {
		ov.TodayDropUsedQuota = globalStat.UsedQuota
	}
	rem := cfg.GlobalDailyDropQuota - ov.TodayDropUsedQuota
	if rem < 0 {
		rem = 0
	}
	ov.TodayDropRemaining = rem
	ov.TodayDropRemainingAmt = BotQuotaToAmount(rem)
	ov.TodayDropUsedAmount = BotQuotaToAmount(ov.TodayDropUsedQuota)
	ov.TodayRechargeAmount = BotQuotaToAmount(ov.TodayRechargeQuota)
	ov.TodayDeductAmount = BotQuotaToAmount(ov.TodayDeductQuota)
	ov.TodayTransferAmount = BotQuotaToAmount(ov.TodayTransferQuota)
	ov.TodayCheckinAmount = BotQuotaToAmount(ov.TodayCheckinQuota)

	_ = DB.Model(&BotAuditLog{}).Where("status = ?", BotAuditStatusApplied).Count(&ov.TotalAppliedCount).Error
	_ = DB.Model(&BotAuditLog{}).Where("status = ?", BotAuditStatusReverted).Count(&ov.TotalRevertedCount).Error
	_ = DB.Model(&BotUserBinding{}).Where("status = ?", BotBindingStatusActive).Count(&ov.ActiveBindingsCount).Error
	_ = DB.Model(&BotClient{}).Where("enabled = ?", true).Count(&ov.EnabledBotClientsCount).Error
	return ov, nil
}

// GetBotClientTodayDropUsage returns today's global and per-bot drop usage for health/diagnostics.
func GetBotClientTodayDropUsage(botId string) (globalUsed int64, botUsed int64) {
	today := BotOpsTodayDate()
	var gs, bs BotDropDailyStat
	if err := DB.Where("stat_date = ? AND scope_type = ? AND scope_key = ?", today, "global", "all").First(&gs).Error; err == nil {
		globalUsed = gs.UsedQuota
	}
	if err := DB.Where("stat_date = ? AND scope_type = ? AND scope_key = ?", today, "bot", botId).First(&bs).Error; err == nil {
		botUsed = bs.UsedQuota
	}
	return globalUsed, botUsed
}

type BotBindingAdminRow struct {
	BotUserBinding
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	MaskedEmail string `json:"masked_email"`
}

func ListBotBindingsAdmin(page, pageSize int, protocol, status, keyword string) ([]BotBindingAdminRow, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	q := DB.Table("bot_user_bindings").
		Select("bot_user_bindings.*, users.username, users.display_name, users.email").
		Joins("LEFT JOIN users ON users.id = bot_user_bindings.user_id")
	if protocol != "" {
		q = q.Where("bot_user_bindings.protocol = ?", protocol)
	}
	if status != "" {
		q = q.Where("bot_user_bindings.status = ?", status)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + strings.ToLower(kw) + "%"
		q = q.Where("LOWER(bot_user_bindings.platform_user_id) LIKE ? OR LOWER(users.username) LIKE ? OR LOWER(users.display_name) LIKE ? OR LOWER(users.email) LIKE ?", like, like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	type joinedRow struct {
		BotUserBinding
		Username    string
		DisplayName string
		Email       string
	}
	var rawRows []joinedRow
	if err := q.Order("bot_user_bindings.id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Scan(&rawRows).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]BotBindingAdminRow, 0, len(rawRows))
	for _, r := range rawRows {
		rows = append(rows, BotBindingAdminRow{
			BotUserBinding: r.BotUserBinding,
			Username:       r.Username,
			DisplayName:    r.DisplayName,
			MaskedEmail:    MaskEmail(r.Email),
		})
	}
	return rows, total, nil
}
