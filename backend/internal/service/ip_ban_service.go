package service

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	IPBanSourceManual   = "manual"
	IPBanSourceAuditLog = "audit_log"

	ipBanMaxReasonRunes    = 500
	ipBanMinIPv4PrefixBits = 16
	ipBanMinIPv6PrefixBits = 48
	ipBanReloadInterval    = 30 * time.Second
	ipBanInitReloadTimeout = 3 * time.Second
	ipBanPublishTimeout    = 2 * time.Second
)

var (
	ErrIPBanNotFound        = infraerrors.NotFound("IP_BAN_NOT_FOUND", "ip ban rule not found")
	ErrIPBanInvalidTarget   = infraerrors.BadRequest("IP_BAN_INVALID_TARGET", "invalid IP address or CIDR")
	ErrIPBanProtectedTarget = infraerrors.BadRequest("IP_BAN_PROTECTED_TARGET", "loopback, link-local, or unspecified addresses cannot be banned")
	ErrIPBanPrefixTooWide   = infraerrors.BadRequest("IP_BAN_PREFIX_TOO_WIDE", "CIDR range is too broad (IPv4 must be >= /16, IPv6 must be >= /48)")
	ErrIPBanCannotBanSelf   = infraerrors.BadRequest("IP_BAN_CANNOT_BAN_SELF", "cannot ban your current client IP address")
	ErrIPBanInvalidDuration = infraerrors.BadRequest("IP_BAN_INVALID_DURATION", "ban duration must be non-negative")
)

// IPBanRecord 对应 PostgreSQL ip_bans 表的一条封禁记录。
type IPBanRecord struct {
	ID               int64      `json:"id"`
	IPOrCIDR         string     `json:"ip_or_cidr"`
	Reason           string     `json:"reason"`
	Source           string     `json:"source"`
	SourceAuditLogID *int64     `json:"source_audit_log_id,omitempty"`
	BannedByUserID   *int64     `json:"banned_by_user_id,omitempty"`
	BannedByEmail    string     `json:"banned_by_email"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// IPBanListFilter 定义封禁 IP 列表筛选与分页条件。
type IPBanListFilter struct {
	Page           int
	PageSize       int
	Query          string
	IncludeExpired bool
}

// IPBanListResult 返回分页封禁列表。
type IPBanListResult struct {
	Items    []IPBanRecord
	Total    int64
	Page     int
	PageSize int
}

// BanIPInput 定义管理员创建或更新封禁规则的入参。
type BanIPInput struct {
	IPOrCIDR         string
	Reason           string
	Source           string
	SourceAuditLogID *int64
	DurationSeconds  int64
	OperatorUserID   *int64
	OperatorEmail    string
	OperatorIP       string
}

// IPBanCheckResult 描述指定 IP 当前的封禁状态（用于操作日志详情快速联动展示）。
type IPBanCheckResult struct {
	IP              string       `json:"ip"`
	Banned          bool         `json:"banned"`
	MatchedRule     string       `json:"matched_rule,omitempty"`
	Ban             *IPBanRecord `json:"ban,omitempty"`
	IsSelf          bool         `json:"is_self"`
	IsProtected     bool         `json:"is_protected"`
	CurrentClientIP string       `json:"current_client_ip,omitempty"`
}

// IPBanChangeBroadcaster 定义跨实例 IP 封禁变更通知通道（由 repository 层基于 Redis 实现）。
type IPBanChangeBroadcaster interface {
	Publish(ctx context.Context) error
	Subscribe(ctx context.Context, onChange func())
}

// IPBanRepository 定义 IP 封禁持久化接口。
type IPBanRepository interface {
	List(ctx context.Context, filter IPBanListFilter) ([]IPBanRecord, int64, error)
	ListActive(ctx context.Context, now time.Time) ([]IPBanRecord, error)
	GetByID(ctx context.Context, id int64) (*IPBanRecord, error)
	GetActiveByIPOrCIDR(ctx context.Context, ipOrCIDR string, now time.Time) (*IPBanRecord, error)
	Upsert(ctx context.Context, rec *IPBanRecord) (*IPBanRecord, error)
	DeleteByID(ctx context.Context, id int64) (*IPBanRecord, error)
	DeleteByIPOrCIDR(ctx context.Context, ipOrCIDR string) (*IPBanRecord, error)
}

type ipBanEntry struct {
	id        int64
	raw       string
	expiresAt time.Time // zero means permanent
}

type ipBanCIDREntry struct {
	prefix netip.Prefix
	entry  ipBanEntry
}

type ipBanSnapshot struct {
	exact map[netip.Addr]ipBanEntry
	cidrs []ipBanCIDREntry
}

// IPBanService 管理 80/443 HTTP/HTTPS 入口 IP/CIDR 封禁规则与进程内高速缓存。
type IPBanService struct {
	repo        IPBanRepository
	broadcaster IPBanChangeBroadcaster
	snapshot    atomic.Pointer[ipBanSnapshot]

	cancel   context.CancelFunc
	wg       sync.WaitGroup
	stopOnce sync.Once
}

// NewIPBanService 创建 IP 封禁服务，并在启动时立即加载生效规则、监听跨实例变更。
func NewIPBanService(repo IPBanRepository, broadcaster IPBanChangeBroadcaster) *IPBanService {
	svc := &IPBanService{
		repo:        repo,
		broadcaster: broadcaster,
	}
	svc.snapshot.Store(&ipBanSnapshot{
		exact: make(map[netip.Addr]ipBanEntry),
	})

	if repo == nil {
		return svc
	}

	initCtx, initCancel := context.WithTimeout(context.Background(), ipBanInitReloadTimeout)
	if err := svc.Reload(initCtx); err != nil {
		slog.Warn("ip_ban: initial reload failed, will retry in background", "error", err)
	}
	initCancel()

	ctx, cancel := context.WithCancel(context.Background())
	svc.cancel = cancel
	svc.wg.Add(1)
	go svc.backgroundLoop(ctx)

	if broadcaster != nil {
		svc.wg.Add(1)
		go func() {
			defer svc.wg.Done()
			broadcaster.Subscribe(ctx, func() {
				reloadCtx, reloadCancel := context.WithTimeout(ctx, ipBanInitReloadTimeout)
				if err := svc.Reload(reloadCtx); err != nil && ctx.Err() == nil {
					slog.Warn("ip_ban: broadcast reload failed", "error", err)
				}
				reloadCancel()
			})
		}()
	}

	return svc
}

// Stop 优雅停止后台刷新与 Redis 订阅协程。
func (s *IPBanService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		s.wg.Wait()
	})
}

func (s *IPBanService) backgroundLoop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(ipBanReloadInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reloadCtx, cancel := context.WithTimeout(ctx, ipBanInitReloadTimeout)
			if err := s.Reload(reloadCtx); err != nil && ctx.Err() == nil {
				slog.Warn("ip_ban: periodic reload failed", "error", err)
			}
			cancel()
		}
	}
}

// Reload 从数据库全量重载当前有效的封禁规则并原子切换内存快照。
func (s *IPBanService) Reload(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return nil
	}
	records, err := s.repo.ListActive(ctx, time.Now().UTC())
	if err != nil {
		return err
	}
	snap := compileIPBanSnapshot(records)
	s.snapshot.Store(snap)
	return nil
}

func compileIPBanSnapshot(records []IPBanRecord) *ipBanSnapshot {
	snap := &ipBanSnapshot{
		exact: make(map[netip.Addr]ipBanEntry, len(records)),
		cidrs: make([]ipBanCIDREntry, 0),
	}
	for _, rec := range records {
		entry := ipBanEntry{
			id:  rec.ID,
			raw: rec.IPOrCIDR,
		}
		if rec.ExpiresAt != nil {
			entry.expiresAt = rec.ExpiresAt.UTC()
		}
		target := strings.TrimSpace(rec.IPOrCIDR)
		if strings.Contains(target, "/") {
			prefix, err := netip.ParsePrefix(target)
			if err != nil {
				continue
			}
			snap.cidrs = append(snap.cidrs, ipBanCIDREntry{
				prefix: prefix.Masked(),
				entry:  entry,
			})
			continue
		}
		addr, ok := parseNormalizedAddr(target)
		if !ok {
			continue
		}
		snap.exact[addr] = entry
	}
	return snap
}

func (s *IPBanService) publishChange(ctx context.Context) {
	if s == nil || s.broadcaster == nil {
		return
	}
	pubCtx, cancel := context.WithTimeout(ctx, ipBanPublishTimeout)
	defer cancel()
	if err := s.broadcaster.Publish(pubCtx); err != nil {
		slog.Warn("ip_ban: publish reload notification failed", "error", err)
	}
}

// parseNormalizedAddr 规范化单个 IP 字符串（去端口、IPv4-mapped IPv6 转 IPv4）。
func parseNormalizedAddr(raw string) (netip.Addr, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return netip.Addr{}, false
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = host
	}
	trimmed = strings.TrimPrefix(strings.TrimSuffix(trimmed, "]"), "[")
	addr, err := netip.ParseAddr(trimmed)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func isProtectedAddr(addr netip.Addr) bool {
	return addr.IsLoopback() ||
		addr.IsUnspecified() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast()
}

func isProtectedPrefix(prefix netip.Prefix) bool {
	addr := prefix.Addr()
	if isProtectedAddr(addr) {
		return true
	}
	if addr.Is4() {
		if prefix.Contains(netip.MustParseAddr("127.0.0.1")) {
			return true
		}
	} else {
		if prefix.Contains(netip.MustParseAddr("::1")) {
			return true
		}
	}
	return false
}

// NormalizeAndValidateBanTarget 校验并规范化封禁目标（支持单个 IPv4/IPv6 或 CIDR），
// 同时阻断回环、未指定地址、过宽网段以及当前操作者自身 IP。
func NormalizeAndValidateBanTarget(rawTarget, operatorIP string) (string, error) {
	trimmed := strings.TrimSpace(rawTarget)
	if trimmed == "" {
		return "", ErrIPBanInvalidTarget
	}

	opAddr, hasOpAddr := parseNormalizedAddr(operatorIP)

	if strings.Contains(trimmed, "/") {
		prefix, err := netip.ParsePrefix(trimmed)
		if err != nil {
			return "", ErrIPBanInvalidTarget
		}
		if prefix.Addr().Is4In6() {
			// 将 ::ffff:a.b.c.d/120 规范为 IPv4 前缀
			bits := prefix.Bits() - 96
			if bits < 0 {
				return "", ErrIPBanPrefixTooWide
			}
			prefix = netip.PrefixFrom(prefix.Addr().Unmap(), bits)
		}
		prefix = prefix.Masked()
		if prefix.Addr().Is4() && prefix.Bits() < ipBanMinIPv4PrefixBits {
			return "", ErrIPBanPrefixTooWide
		}
		if prefix.Addr().Is6() && prefix.Bits() < ipBanMinIPv6PrefixBits {
			return "", ErrIPBanPrefixTooWide
		}
		if isProtectedPrefix(prefix) {
			return "", ErrIPBanProtectedTarget
		}
		if hasOpAddr && prefix.Contains(opAddr) {
			return "", ErrIPBanCannotBanSelf
		}
		return prefix.String(), nil
	}

	addr, ok := parseNormalizedAddr(trimmed)
	if !ok {
		return "", ErrIPBanInvalidTarget
	}
	if isProtectedAddr(addr) {
		return "", ErrIPBanProtectedTarget
	}
	if hasOpAddr && addr == opAddr {
		return "", ErrIPBanCannotBanSelf
	}
	return addr.String(), nil
}

// IsIPBanned 高性能无锁判定指定 IP 当前是否处于封禁中。
func (s *IPBanService) IsIPBanned(rawIP string) bool {
	_, matched := s.matchActiveIP(rawIP, time.Now().UTC())
	return matched
}

// IsAnyIPBanned 判定多个候选 IP 中是否存在任一已封禁 IP。
func (s *IPBanService) IsAnyIPBanned(rawIPs ...string) bool {
	if s == nil {
		return false
	}
	now := time.Now().UTC()
	for _, candidate := range rawIPs {
		if _, matched := s.matchActiveIP(candidate, now); matched {
			return true
		}
	}
	return false
}

func (s *IPBanService) matchActiveIP(rawIP string, now time.Time) (ipBanEntry, bool) {
	if s == nil {
		return ipBanEntry{}, false
	}
	addr, ok := parseNormalizedAddr(rawIP)
	if !ok || isProtectedAddr(addr) {
		return ipBanEntry{}, false
	}
	snap := s.snapshot.Load()
	if snap == nil {
		return ipBanEntry{}, false
	}
	if entry, exists := snap.exact[addr]; exists {
		if entry.expiresAt.IsZero() || now.Before(entry.expiresAt) {
			return entry, true
		}
	}
	for _, item := range snap.cidrs {
		if item.prefix.Contains(addr) {
			if item.entry.expiresAt.IsZero() || now.Before(item.entry.expiresAt) {
				return item.entry, true
			}
		}
	}
	return ipBanEntry{}, false
}

// Ban 创建或覆盖一条 IP/CIDR 封禁规则，并立即生效（本机 + Redis 广播）。
func (s *IPBanService) Ban(ctx context.Context, input BanIPInput) (*IPBanRecord, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("ip ban service not initialized")
	}
	normalizedTarget, err := NormalizeAndValidateBanTarget(input.IPOrCIDR, input.OperatorIP)
	if err != nil {
		return nil, err
	}
	if input.DurationSeconds < 0 {
		return nil, ErrIPBanInvalidDuration
	}

	source := strings.TrimSpace(input.Source)
	if source != IPBanSourceAuditLog {
		source = IPBanSourceManual
	}
	reason := strings.TrimSpace(input.Reason)
	if utf8.RuneCountInString(reason) > ipBanMaxReasonRunes {
		reason = string([]rune(reason)[:ipBanMaxReasonRunes])
	}

	var expiresAt *time.Time
	if input.DurationSeconds > 0 {
		t := time.Now().UTC().Add(time.Duration(input.DurationSeconds) * time.Second)
		expiresAt = &t
	}

	rec := &IPBanRecord{
		IPOrCIDR:         normalizedTarget,
		Reason:           reason,
		Source:           source,
		SourceAuditLogID: input.SourceAuditLogID,
		BannedByUserID:   input.OperatorUserID,
		BannedByEmail:    strings.TrimSpace(input.OperatorEmail),
		ExpiresAt:        expiresAt,
	}

	saved, err := s.repo.Upsert(ctx, rec)
	if err != nil {
		return nil, err
	}
	if reloadErr := s.Reload(ctx); reloadErr != nil {
		slog.Warn("ip_ban: reload after ban failed", "error", reloadErr)
	}
	s.publishChange(ctx)
	return saved, nil
}

// UnbanByID 按记录 ID 取消封禁并立即刷新生效规则。
func (s *IPBanService) UnbanByID(ctx context.Context, id int64) (*IPBanRecord, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("ip ban service not initialized")
	}
	if id <= 0 {
		return nil, ErrIPBanNotFound
	}
	deleted, err := s.repo.DeleteByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if deleted == nil {
		return nil, ErrIPBanNotFound
	}
	if reloadErr := s.Reload(ctx); reloadErr != nil {
		slog.Warn("ip_ban: reload after unban failed", "error", reloadErr)
	}
	s.publishChange(ctx)
	return deleted, nil
}

// UnbanByIP 按 IP 或 CIDR 取消封禁并立即刷新生效规则。
func (s *IPBanService) UnbanByIP(ctx context.Context, rawTarget string) (*IPBanRecord, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("ip ban service not initialized")
	}
	target := strings.TrimSpace(rawTarget)
	if target == "" {
		return nil, ErrIPBanInvalidTarget
	}
	if strings.Contains(target, "/") {
		prefix, err := netip.ParsePrefix(target)
		if err != nil {
			return nil, ErrIPBanInvalidTarget
		}
		target = prefix.Masked().String()
	} else {
		addr, ok := parseNormalizedAddr(target)
		if !ok {
			return nil, ErrIPBanInvalidTarget
		}
		target = addr.String()
	}

	deleted, err := s.repo.DeleteByIPOrCIDR(ctx, target)
	if err != nil {
		return nil, err
	}
	if deleted == nil {
		return nil, ErrIPBanNotFound
	}
	if reloadErr := s.Reload(ctx); reloadErr != nil {
		slog.Warn("ip_ban: reload after unban by ip failed", "error", reloadErr)
	}
	s.publishChange(ctx)
	return deleted, nil
}

// List 分页查询已封禁 IP 列表。
func (s *IPBanService) List(ctx context.Context, filter IPBanListFilter) (*IPBanListResult, error) {
	if s == nil || s.repo == nil {
		return &IPBanListResult{Items: []IPBanRecord{}, Page: 1, PageSize: 20}, nil
	}
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 {
		filter.PageSize = 20
	}
	if filter.PageSize > 200 {
		filter.PageSize = 200
	}
	filter.Query = strings.TrimSpace(filter.Query)

	items, total, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []IPBanRecord{}
	}
	return &IPBanListResult{
		Items:    items,
		Total:    total,
		Page:     filter.Page,
		PageSize: filter.PageSize,
	}, nil
}

// CheckStatus 查询目标 IP 当前的封禁状态、是否被网段覆盖以及是否为当前管理员自身 IP。
func (s *IPBanService) CheckStatus(ctx context.Context, rawTarget, operatorIP string) (*IPBanCheckResult, error) {
	addr, ok := parseNormalizedAddr(rawTarget)
	if !ok {
		return nil, ErrIPBanInvalidTarget
	}
	normalized := addr.String()
	opAddr, hasOpAddr := parseNormalizedAddr(operatorIP)
	res := &IPBanCheckResult{
		IP:          normalized,
		IsSelf:      hasOpAddr && addr == opAddr,
		IsProtected: isProtectedAddr(addr),
	}
	if hasOpAddr {
		res.CurrentClientIP = opAddr.String()
	}
	if res.IsProtected {
		return res, nil
	}

	now := time.Now().UTC()
	if s != nil && s.repo != nil {
		rec, err := s.repo.GetActiveByIPOrCIDR(ctx, normalized, now)
		if err != nil {
			return nil, err
		}
		if rec != nil {
			res.Banned = true
			res.MatchedRule = rec.IPOrCIDR
			res.Ban = rec
			return res, nil
		}
	}

	// 若未精确匹配，检查是否被活跃的 CIDR 规则覆盖
	if entry, matched := s.matchActiveIP(normalized, now); matched {
		res.Banned = true
		res.MatchedRule = entry.raw
		if s != nil && s.repo != nil && entry.id > 0 {
			if rec, err := s.repo.GetByID(ctx, entry.id); err == nil && rec != nil {
				res.Ban = rec
			}
		}
	}
	return res, nil
}
