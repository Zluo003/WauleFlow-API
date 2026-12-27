package service

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const defaultMediaAccountCooldown = 60 * time.Second

// VideoDispatchCandidate 描述经过过滤与优先级/权重排序后的单个待尝试视频账号候选。
type VideoDispatchCandidate struct {
	Account       MediaAccountRecord
	Binding       MediaAccountModelBinding
	Creds         VideoAccountCredentials
	Adapter       VideoUpstreamAdapter
	UpstreamModel string
}

// ImageDispatchCandidate 描述经过过滤与优先级/权重排序后的单个待尝试图片账号候选。
type ImageDispatchCandidate struct {
	Account       MediaAccountRecord
	Binding       MediaAccountModelBinding
	Creds         VideoAccountCredentials
	Adapter       ImageUpstreamAdapter
	UpstreamModel string
}

// ImageDispatchSelection 区分“当前有空闲槽位的候选”与“健康但满并发的账号数”，用于满并发自动入列等待。
type ImageDispatchSelection struct {
	Candidates           []ImageDispatchCandidate
	TotalHealthyAccounts int
	BusyHealthyAccounts  int
}

// LockedImageAccountCheck 描述二阶段锁号任务对原绑定账号的可用性与并发检查结果。
type LockedImageAccountCheck struct {
	Candidate *ImageDispatchCandidate
	Busy      bool
	Reason    string
}

type closeableMediaAdapter interface {
	Close()
}

type accountCloseableMediaAdapter interface {
	CloseAccount(accountID int64)
}

// AudioDispatchCandidate 描述经过过滤与优先级/权重排序后的单个待尝试音频账号候选。
type AudioDispatchCandidate struct {
	Account       MediaAccountRecord
	Binding       MediaAccountModelBinding
	Creds         VideoAccountCredentials
	Adapter       AudioUpstreamAdapter
	UpstreamModel string
}

// MediaAccountService 管理多供应商视频/图片/音频账号池 CRUD、密钥加解密、加权优先级调度、冷却与连通性探测。
type MediaAccountService struct {
	repo       MediaAccountRepository
	encryptor  SecretEncryptor
	httpClient *http.Client

	mu            sync.RWMutex
	adapters      map[string]VideoUpstreamAdapter
	imageAdapters map[string]ImageUpstreamAdapter
	audioAdapters map[string]AudioUpstreamAdapter
}

func NewMediaAccountService(repo MediaAccountRepository, encryptor SecretEncryptor) *MediaAccountService {
	client := &http.Client{Timeout: 90 * time.Second}
	svc := &MediaAccountService{
		repo:          repo,
		encryptor:     encryptor,
		httpClient:    client,
		adapters:      make(map[string]VideoUpstreamAdapter, 7),
		imageAdapters: make(map[string]ImageUpstreamAdapter, 5),
		audioAdapters: make(map[string]AudioUpstreamAdapter, 2),
	}
	svc.registerDefaultAdapters(client)
	return svc
}

func (s *MediaAccountService) registerDefaultAdapters(client *http.Client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.adapters[VideoAdapterSeedanceOfficial] = NewSeedanceOfficialAdapter(client)
	s.adapters[VideoAdapterMaiTokenSDJ] = NewMaiTokenSDJVideoAdapter(client)
	s.adapters[VideoAdapterMaiTokenKling] = NewMaiTokenKlingVideoAdapter(client)
	s.adapters[VideoAdapterNSKeven] = NewNSKevenVideoAdapter(client)
	s.adapters[VideoAdapterMaiToken] = NewMaiTokenVideoAdapter(client)
	s.adapters[VideoAdapterOairegbox] = NewOairegboxVideoAdapter(client)
	s.adapters[VideoAdapterXingAPI] = NewXingAPIVideoAdapter(client)
	s.imageAdapters[VideoAdapterMaiToken] = NewMaiTokenImageAdapter(client)
	s.imageAdapters[ImageAdapterMaiTokenSeedreamEco] = NewMaiTokenSeedreamEcoImageAdapter(client)
	s.imageAdapters[ImageAdapterOpenAIImages] = NewOpenAIImagesMediaAdapter(client)
	s.imageAdapters[VideoAdapterOairegbox] = NewOairegboxImageAdapter(client)
	if _, exists := s.imageAdapters[ImageAdapterMidjourney]; !exists {
		s.imageAdapters[ImageAdapterMidjourney] = NewMidjourneyImageAdapter(nil)
	}
	s.audioAdapters[VideoAdapterMaiToken] = NewMaiTokenAudioAdapter(client)
	s.audioAdapters[AudioAdapterAPIMart] = NewAPIMartAudioAdapter(client)
}

// SetAudioAdapter 允许替换或注入指定音频适配器实现（供单元测试使用）。
func (s *MediaAccountService) SetAudioAdapter(adapterType string, adapter AudioUpstreamAdapter) {
	if s == nil || adapter == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(adapterType))
	if key == "" {
		return
	}
	s.mu.Lock()
	s.audioAdapters[key] = adapter
	s.mu.Unlock()
}

// SetImageAdapter 允许替换或注入指定图片适配器实现（供单元测试使用）。
func (s *MediaAccountService) SetImageAdapter(adapterType string, adapter ImageUpstreamAdapter) {
	if s == nil || adapter == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(adapterType))
	if key == "" {
		return
	}
	s.mu.Lock()
	s.imageAdapters[key] = adapter
	s.mu.Unlock()
}

// Close 优雅关闭具备长连接的媒体适配器（如 Midjourney Discord Gateway）。
func (s *MediaAccountService) Close() {
	if s == nil {
		return
	}
	s.mu.RLock()
	adapters := make([]ImageUpstreamAdapter, 0, len(s.imageAdapters))
	for _, a := range s.imageAdapters {
		adapters = append(adapters, a)
	}
	s.mu.RUnlock()
	for _, a := range adapters {
		if c, ok := a.(closeableMediaAdapter); ok {
			c.Close()
		}
	}
}

func (s *MediaAccountService) closeAccountAdapterConnection(adapterType string, accountID int64) {
	if s == nil || accountID <= 0 {
		return
	}
	if a := s.GetImageAdapter(adapterType); a != nil {
		if c, ok := a.(accountCloseableMediaAdapter); ok {
			c.CloseAccount(accountID)
		}
	}
}

// SetHTTPClient 允许测试注入自定义 http.Client（同步刷新视频与图片内置适配器）。
func (s *MediaAccountService) SetHTTPClient(client *http.Client) {
	if s == nil || client == nil {
		return
	}
	s.httpClient = client
	s.registerDefaultAdapters(client)
}

func (s *MediaAccountService) GetAdapter(adapterType string) VideoUpstreamAdapter {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.adapters[strings.ToLower(strings.TrimSpace(adapterType))]
}

func (s *MediaAccountService) GetImageAdapter(adapterType string) ImageUpstreamAdapter {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.imageAdapters[strings.ToLower(strings.TrimSpace(adapterType))]
}

func (s *MediaAccountService) GetAudioAdapter(adapterType string) AudioUpstreamAdapter {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.audioAdapters[strings.ToLower(strings.TrimSpace(adapterType))]
}

func (s *MediaAccountService) GetCatalog() *MediaAccountCatalogResponse {
	return GetMediaAccountAdminCatalog()
}

func (s *MediaAccountService) GetCatalogByModality(modality string) *MediaAccountCatalogResponse {
	return GetMediaAccountAdminCatalogByModality(modality)
}

// List 返回分页的视频账号池列表及 7 个内置视频模型的实时供应商覆盖统计。
func (s *MediaAccountService) List(ctx context.Context, filter MediaAccountListFilter) (*MediaAccountListResponse, error) {
	if s.repo == nil {
		return &MediaAccountListResponse{
			Items:         []MediaAccountRecord{},
			ModelCoverage: computeVideoModelCoverage(nil),
			Page:          1,
			PageSize:      20,
		}, nil
	}
	if strings.TrimSpace(filter.Modality) == "" {
		filter.Modality = MediaModalityVideo
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 || filter.PageSize > 100 {
		filter.PageSize = 20
	}

	items, total, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, err
	}
	if len(items) > 0 {
		ids := make([]int64, 0, len(items))
		for i := range items {
			items[i].OutputStorageRule = items[i].ResolveOutputStorageRule()
			if items[i].GroupIDs == nil {
				items[i].GroupIDs = []int64{}
			}
			if items[i].Groups == nil {
				items[i].Groups = []MediaAccountGroupBrief{}
			}
			ids = append(ids, items[i].ID)
		}
		if activeMap, cntErr := s.repo.CountActiveTasksByAccountIDs(ctx, ids); cntErr == nil {
			for i := range items {
				items[i].ActiveTasks = activeMap[items[i].ID]
			}
		}
	}

	allAccounts, _ := s.repo.ListAllByModality(ctx, filter.Modality)
	var coverage []VideoModelCoverageItem
	switch strings.ToLower(strings.TrimSpace(filter.Modality)) {
	case MediaModalityImage:
		coverage = computeImageModelCoverage(allAccounts)
	case MediaModalityAudio:
		coverage = computeAudioModelCoverage(allAccounts)
	default:
		coverage = computeVideoModelCoverage(allAccounts)
	}
	return &MediaAccountListResponse{
		Items:         items,
		Total:         total,
		Page:          filter.Page,
		PageSize:      filter.PageSize,
		ModelCoverage: coverage,
	}, nil
}

func computeImageModelCoverage(accounts []MediaAccountRecord) []VideoModelCoverageItem {
	type coverageAcc struct {
		count    int
		adapters map[string]struct{}
	}
	stats := make(map[string]*coverageAcc, len(builtinImageModelSpecs))
	for _, spec := range builtinImageModelSpecs {
		stats[spec.ID] = &coverageAcc{adapters: make(map[string]struct{})}
	}

	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		for _, binding := range acc.SupportedModels {
			if !binding.Enabled {
				continue
			}
			logical := strings.ToLower(strings.TrimSpace(binding.LogicalModel))
			if canonical := canonicalBuiltinMediaModelID(logical); canonical != "" {
				logical = canonical
			}
			entry, ok := stats[logical]
			if !ok {
				continue
			}
			entry.count++
			if acc.AdapterType != "" {
				entry.adapters[acc.AdapterType] = struct{}{}
			}
		}
	}

	out := make([]VideoModelCoverageItem, 0, len(builtinImageModelSpecs))
	for _, spec := range builtinImageModelSpecs {
		entry := stats[spec.ID]
		adapterList := make([]string, 0, len(entry.adapters))
		for a := range entry.adapters {
			adapterList = append(adapterList, a)
		}
		sort.Strings(adapterList)
		out = append(out, VideoModelCoverageItem{
			LogicalModel:   spec.ID,
			Label:          spec.Label,
			ActiveAccounts: entry.count,
			Adapters:       adapterList,
		})
	}
	return out
}

func computeAudioModelCoverage(accounts []MediaAccountRecord) []VideoModelCoverageItem {
	type coverageAcc struct {
		count    int
		adapters map[string]struct{}
	}
	stats := make(map[string]*coverageAcc, len(builtinAudioModelSpecs))
	for _, spec := range builtinAudioModelSpecs {
		stats[spec.ID] = &coverageAcc{adapters: make(map[string]struct{})}
	}

	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		for _, binding := range acc.SupportedModels {
			if !binding.Enabled {
				continue
			}
			logical := strings.ToLower(strings.TrimSpace(binding.LogicalModel))
			if spec, ok := GetBuiltinAudioModelSpec(logical); ok {
				logical = spec.ID
			}
			entry, ok := stats[logical]
			if !ok {
				continue
			}
			entry.count++
			if acc.AdapterType != "" {
				entry.adapters[acc.AdapterType] = struct{}{}
			}
		}
	}

	out := make([]VideoModelCoverageItem, 0, len(builtinAudioModelSpecs))
	for _, spec := range builtinAudioModelSpecs {
		entry := stats[spec.ID]
		adapterList := make([]string, 0, len(entry.adapters))
		for a := range entry.adapters {
			adapterList = append(adapterList, a)
		}
		sort.Strings(adapterList)
		out = append(out, VideoModelCoverageItem{
			LogicalModel:   spec.ID,
			Label:          spec.Label,
			ActiveAccounts: entry.count,
			Adapters:       adapterList,
		})
	}
	return out
}

func computeVideoModelCoverage(accounts []MediaAccountRecord) []VideoModelCoverageItem {
	type coverageAcc struct {
		count    int
		adapters map[string]struct{}
	}
	stats := make(map[string]*coverageAcc, len(builtinVideoModelSpecs))
	for _, spec := range builtinVideoModelSpecs {
		stats[spec.ID] = &coverageAcc{adapters: make(map[string]struct{})}
	}

	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		for _, binding := range acc.SupportedModels {
			if !binding.Enabled {
				continue
			}
			logical := strings.ToLower(strings.TrimSpace(binding.LogicalModel))
			if canonical := canonicalBuiltinMediaModelID(logical); canonical != "" {
				logical = canonical
			}
			entry, ok := stats[logical]
			if !ok {
				continue
			}
			entry.count++
			if acc.AdapterType != "" {
				entry.adapters[acc.AdapterType] = struct{}{}
			}
		}
	}

	out := make([]VideoModelCoverageItem, 0, len(builtinVideoModelSpecs))
	for _, spec := range builtinVideoModelSpecs {
		entry := stats[spec.ID]
		adapterList := make([]string, 0, len(entry.adapters))
		for a := range entry.adapters {
			adapterList = append(adapterList, a)
		}
		sort.Strings(adapterList)
		out = append(out, VideoModelCoverageItem{
			LogicalModel:   spec.ID,
			Label:          spec.Label,
			ActiveAccounts: entry.count,
			Adapters:       adapterList,
		})
	}
	return out
}

func (s *MediaAccountService) Create(ctx context.Context, input CreateMediaAccountInput) (*MediaAccountRecord, error) {
	if s.repo == nil {
		return nil, infraerrors.InternalServer("MEDIA_ACCOUNT_REPO_UNAVAILABLE", "media account repository is not available")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 128 {
		return nil, infraerrors.BadRequest("INVALID_ACCOUNT_NAME", "account name must be 1..128 characters")
	}
	modality := strings.ToLower(strings.TrimSpace(input.Modality))
	if modality == "" {
		modality = MediaModalityVideo
	}
	if modality != MediaModalityVideo && modality != MediaModalityImage && modality != MediaModalityAudio {
		return nil, infraerrors.BadRequest("INVALID_MODALITY", "modality must be video, image, or audio")
	}

	adapterType := strings.ToLower(strings.TrimSpace(input.AdapterType))
	defaultBaseURL, defaultModels, err := resolveAdapterDefaults(modality, adapterType)
	if err != nil {
		return nil, err
	}
	apiKey := strings.TrimSpace(input.APIKey)
	if apiKey == "" {
		return nil, infraerrors.BadRequest("API_KEY_REQUIRED", "api_key is required")
	}
	encrypted, masked, err := s.encryptAPIKey(apiKey)
	if err != nil {
		return nil, err
	}

	baseURL := strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	bindings := normalizeMediaAccountBindingsForModality(modality, adapterType, input.SupportedModels, defaultModels)
	concurrency := input.ConcurrencyLimit
	if concurrency < 1 {
		if adapterType == ImageAdapterMidjourney {
			concurrency = 3
		} else {
			concurrency = 5
		}
	}
	priority := input.Priority
	if priority == 0 {
		priority = 50
	}
	weight := input.Weight
	if weight < 1 {
		weight = 100
	}
	rate := input.RateMultiplier
	if rate <= 0 {
		rate = 1.0
	}
	status := strings.ToLower(strings.TrimSpace(input.Status))
	if status == "" {
		status = MediaAccountStatusActive
	}
	if status != MediaAccountStatusActive && status != MediaAccountStatusDisabled {
		return nil, infraerrors.BadRequest("INVALID_STATUS", "status must be active or disabled")
	}
	schedulable := true
	if input.Schedulable != nil {
		schedulable = *input.Schedulable
	}
	storageRule, ruleErr := NormalizeMediaOutputStorageRule(input.OutputStorageRule)
	if ruleErr != nil {
		return nil, ruleErr
	}
	if adapterType == ImageAdapterMidjourney {
		if storageRule == MediaOutputStorageRuleForwardURL {
			return nil, infraerrors.BadRequest("INVALID_OUTPUT_STORAGE_RULE", "midjourney_discord must persist outputs to OSS and does not support forward_url")
		}
		storageRule = MediaOutputStorageRuleFollowGlobal
	}

	extra := map[string]any{
		mediaAccountExtraKeyOutputStorageRule: storageRule,
	}
	if adapterType == ImageAdapterMidjourney {
		serverID, channelID, proxyURL, extraErr := validateAndExtractMidjourneyExtra(input.Extra)
		if extraErr != nil {
			return nil, extraErr
		}
		extra[mediaAccountExtraKeyServerID] = serverID
		extra[mediaAccountExtraKeyChannelID] = channelID
		if proxyURL != "" {
			extra[mediaAccountExtraKeyProxyURL] = proxyURL
		}
	}

	groupIDs, groupErr := normalizeMediaAccountGroupIDs(input.GroupIDs)
	if groupErr != nil {
		return nil, groupErr
	}

	rec := &MediaAccountRecord{
		Name:              name,
		Modality:          modality,
		AdapterType:       adapterType,
		BaseURL:           baseURL,
		APIKeyEncrypted:   encrypted,
		APIKeyConfigured:  true,
		APIKeyMasked:      masked,
		SupportedModels:   bindings,
		GroupIDs:          groupIDs,
		Groups:            []MediaAccountGroupBrief{},
		ConcurrencyLimit:  concurrency,
		Priority:          priority,
		Weight:            weight,
		RateMultiplier:    rate,
		PricingOverride:   nonNilAnyMap(input.PricingOverride),
		OutputStorageRule: storageRule,
		Status:            status,
		Schedulable:       schedulable,
		Notes:             strings.TrimSpace(input.Notes),
		Extra:             extra,
	}
	if err := s.repo.Create(ctx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *MediaAccountService) Update(ctx context.Context, id int64, input UpdateMediaAccountInput) (*MediaAccountRecord, error) {
	if s.repo == nil {
		return nil, infraerrors.InternalServer("MEDIA_ACCOUNT_REPO_UNAVAILABLE", "media account repository is not available")
	}
	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrMediaAccountNotFound
	}

	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 128 {
		return nil, infraerrors.BadRequest("INVALID_ACCOUNT_NAME", "account name must be 1..128 characters")
	}
	modality := strings.ToLower(strings.TrimSpace(input.Modality))
	if modality == "" {
		modality = existing.Modality
	}
	adapterType := strings.ToLower(strings.TrimSpace(input.AdapterType))
	if adapterType == "" {
		adapterType = existing.AdapterType
	}
	defaultBaseURL, _, err := resolveAdapterDefaults(modality, adapterType)
	if err != nil {
		return nil, err
	}

	encrypted := existing.APIKeyEncrypted
	masked := existing.APIKeyMasked
	if trimmedKey := strings.TrimSpace(input.APIKey); trimmedKey != "" {
		enc, msk, encErr := s.encryptAPIKey(trimmedKey)
		if encErr != nil {
			return nil, encErr
		}
		encrypted = enc
		masked = msk
	}

	baseURL := strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	bindings := existing.SupportedModels
	if input.SupportedModels != nil {
		bindings = normalizeMediaAccountBindingsForModality(modality, adapterType, input.SupportedModels, nil)
	}
	concurrency := input.ConcurrencyLimit
	if concurrency < 1 {
		concurrency = existing.ConcurrencyLimit
	}
	priority := input.Priority
	if priority == 0 {
		priority = existing.Priority
	}
	weight := input.Weight
	if weight < 1 {
		weight = existing.Weight
	}
	rate := input.RateMultiplier
	if rate <= 0 {
		rate = existing.RateMultiplier
	}
	status := strings.ToLower(strings.TrimSpace(input.Status))
	if status == "" {
		status = existing.Status
	}
	if status != MediaAccountStatusActive && status != MediaAccountStatusDisabled {
		return nil, infraerrors.BadRequest("INVALID_STATUS", "status must be active or disabled")
	}
	schedulable := existing.Schedulable
	if input.Schedulable != nil {
		schedulable = *input.Schedulable
	}
	pricingOverride := existing.PricingOverride
	if input.PricingOverride != nil {
		pricingOverride = input.PricingOverride
	}
	storageRule := existing.ResolveOutputStorageRule()
	if strings.TrimSpace(input.OutputStorageRule) != "" {
		var ruleErr error
		storageRule, ruleErr = NormalizeMediaOutputStorageRule(input.OutputStorageRule)
		if ruleErr != nil {
			return nil, ruleErr
		}
	}
	if adapterType == ImageAdapterMidjourney {
		if storageRule == MediaOutputStorageRuleForwardURL {
			return nil, infraerrors.BadRequest("INVALID_OUTPUT_STORAGE_RULE", "midjourney_discord must persist outputs to OSS and does not support forward_url")
		}
		storageRule = MediaOutputStorageRuleFollowGlobal
	}
	extra := nonNilAnyMap(cloneAnyMap(existing.Extra))
	extra[mediaAccountExtraKeyOutputStorageRule] = storageRule
	if adapterType == ImageAdapterMidjourney {
		if input.Extra != nil {
			if raw, exists := input.Extra[mediaAccountExtraKeyServerID]; exists {
				extra[mediaAccountExtraKeyServerID] = raw
			}
			if raw, exists := input.Extra[mediaAccountExtraKeyChannelID]; exists {
				extra[mediaAccountExtraKeyChannelID] = raw
			}
			if raw, exists := input.Extra[mediaAccountExtraKeyProxyURL]; exists {
				extra[mediaAccountExtraKeyProxyURL] = raw
			}
		}
		serverID, channelID, proxyURL, extraErr := validateAndExtractMidjourneyExtra(extra)
		if extraErr != nil {
			return nil, extraErr
		}
		extra[mediaAccountExtraKeyServerID] = serverID
		extra[mediaAccountExtraKeyChannelID] = channelID
		if proxyURL != "" {
			extra[mediaAccountExtraKeyProxyURL] = proxyURL
		} else {
			delete(extra, mediaAccountExtraKeyProxyURL)
		}
	}
	prevAdapterType := existing.AdapterType

	if input.GroupIDs != nil {
		groupIDs, groupErr := normalizeMediaAccountGroupIDs(*input.GroupIDs)
		if groupErr != nil {
			return nil, groupErr
		}
		existing.GroupIDs = groupIDs
	} else if existing.GroupIDs == nil {
		existing.GroupIDs = []int64{}
	}

	existing.Name = name
	existing.Modality = modality
	existing.AdapterType = adapterType
	existing.BaseURL = baseURL
	existing.APIKeyEncrypted = encrypted
	existing.APIKeyConfigured = strings.TrimSpace(encrypted) != ""
	existing.APIKeyMasked = masked
	existing.SupportedModels = bindings
	existing.ConcurrencyLimit = concurrency
	existing.Priority = priority
	existing.Weight = weight
	existing.RateMultiplier = rate
	existing.PricingOverride = nonNilAnyMap(pricingOverride)
	existing.OutputStorageRule = storageRule
	existing.Extra = extra
	existing.Status = status
	existing.Schedulable = schedulable
	existing.Notes = strings.TrimSpace(input.Notes)

	if err := s.repo.Update(ctx, existing); err != nil {
		return nil, err
	}
	if prevAdapterType == ImageAdapterMidjourney || adapterType == ImageAdapterMidjourney {
		s.closeAccountAdapterConnection(ImageAdapterMidjourney, existing.ID)
	}
	if cnt, cntErr := s.repo.CountActiveTasksByAccountID(ctx, existing.ID); cntErr == nil {
		existing.ActiveTasks = cnt
	}
	return existing, nil
}

func (s *MediaAccountService) UpdateStatus(ctx context.Context, id int64, input UpdateMediaAccountStatusInput) (*MediaAccountRecord, error) {
	if s.repo == nil {
		return nil, infraerrors.InternalServer("MEDIA_ACCOUNT_REPO_UNAVAILABLE", "media account repository is not available")
	}
	if input.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*input.Status))
		if st != MediaAccountStatusActive && st != MediaAccountStatusDisabled {
			return nil, infraerrors.BadRequest("INVALID_STATUS", "status must be active or disabled")
		}
		input.Status = &st
	}
	rec, err := s.repo.UpdateStatus(ctx, id, input.Status, input.Schedulable, input.ClearCooldown)
	if err != nil {
		return nil, err
	}
	if rec != nil {
		rec.OutputStorageRule = rec.ResolveOutputStorageRule()
		if rec.AdapterType == ImageAdapterMidjourney && (rec.Status != MediaAccountStatusActive || !rec.Schedulable) {
			s.closeAccountAdapterConnection(ImageAdapterMidjourney, rec.ID)
		}
		if cnt, cntErr := s.repo.CountActiveTasksByAccountID(ctx, rec.ID); cntErr == nil {
			rec.ActiveTasks = cnt
		}
	}
	return rec, nil
}

func (s *MediaAccountService) Delete(ctx context.Context, id int64) error {
	if s.repo == nil {
		return infraerrors.InternalServer("MEDIA_ACCOUNT_REPO_UNAVAILABLE", "media account repository is not available")
	}
	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrMediaAccountNotFound
	}
	activeCount, err := s.repo.CountActiveTasksByAccountID(ctx, id)
	if err != nil {
		return err
	}
	if activeCount > 0 {
		return ErrMediaAccountInUse
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	if existing.AdapterType == ImageAdapterMidjourney {
		s.closeAccountAdapterConnection(ImageAdapterMidjourney, id)
	}
	return nil
}

// TestDraft 免落库探测上游连通性与鉴权；支持 video/image 双模态；编辑态传 account_id 且 api_key 为空时复用原加密密钥与模态。
func (s *MediaAccountService) TestDraft(ctx context.Context, input TestMediaAccountInput) (*MediaAccountTestResult, error) {
	modality := strings.ToLower(strings.TrimSpace(input.Modality))
	adapterType := strings.ToLower(strings.TrimSpace(input.AdapterType))
	baseURL := strings.TrimSpace(input.BaseURL)
	apiKey := strings.TrimSpace(input.APIKey)
	mergedExtra := cloneAnyMap(input.Extra)

	if input.AccountID > 0 && s.repo != nil {
		existing, err := s.repo.GetByID(ctx, input.AccountID)
		if err != nil {
			return nil, err
		}
		if existing == nil {
			return nil, ErrMediaAccountNotFound
		}
		if modality == "" {
			modality = existing.Modality
		}
		if adapterType == "" {
			adapterType = existing.AdapterType
		}
		if baseURL == "" {
			baseURL = existing.BaseURL
		}
		if apiKey == "" {
			dec, decErr := s.decryptAPIKey(existing.APIKeyEncrypted)
			if decErr != nil {
				return nil, infraerrors.InternalServer("DECRYPT_KEY_FAILED", "failed to decrypt stored api_key")
			}
			apiKey = dec
		}
		if len(existing.Extra) > 0 {
			combined := cloneAnyMap(existing.Extra)
			if combined == nil {
				combined = map[string]any{}
			}
			for k, v := range mergedExtra {
				combined[k] = v
			}
			mergedExtra = combined
		}
	}

	if modality == "" {
		modality = MediaModalityVideo
	}
	if apiKey == "" {
		return nil, infraerrors.BadRequest("API_KEY_REQUIRED", "api_key is required for connection test")
	}

	if modality == MediaModalityAudio {
		audioAdapter := s.GetAudioAdapter(adapterType)
		if audioAdapter == nil {
			return nil, infraerrors.BadRequest("INVALID_ADAPTER_TYPE", "adapter_type must be maitoken or apimart for audio modality")
		}
		if baseURL == "" {
			if meta, ok := GetAudioAdapterCatalogItem(adapterType); ok {
				baseURL = meta.DefaultBaseURL
			}
		}
		return audioAdapter.TestConnection(ctx, VideoAccountCredentials{
			AccountID:   input.AccountID,
			AdapterType: adapterType,
			BaseURL:     baseURL,
			APIKey:      apiKey,
			Extra:       mergedExtra,
		})
	}

	if modality == MediaModalityImage {
		imgAdapter := s.GetImageAdapter(adapterType)
		if imgAdapter == nil {
			return nil, infraerrors.BadRequest("INVALID_ADAPTER_TYPE", "adapter_type must be maitoken, maitoken_seedream_eco, openai_images, oairegbox, or midjourney_discord for image modality")
		}
		if adapterType == ImageAdapterMidjourney {
			serverID, channelID, proxyURL, extraErr := validateAndExtractMidjourneyExtra(mergedExtra)
			if extraErr != nil {
				return nil, extraErr
			}
			mergedExtra = map[string]any{
				mediaAccountExtraKeyServerID:  serverID,
				mediaAccountExtraKeyChannelID: channelID,
			}
			if proxyURL != "" {
				mergedExtra[mediaAccountExtraKeyProxyURL] = proxyURL
			}
		} else if baseURL == "" {
			if meta, ok := GetImageAdapterCatalogItem(adapterType); ok {
				baseURL = meta.DefaultBaseURL
			}
		}
		return imgAdapter.TestConnection(ctx, VideoAccountCredentials{
			AccountID:   input.AccountID,
			AdapterType: adapterType,
			BaseURL:     baseURL,
			APIKey:      apiKey,
			Extra:       mergedExtra,
		})
	}

	adapter := s.GetAdapter(adapterType)
	if adapter == nil {
		return nil, infraerrors.BadRequest("INVALID_ADAPTER_TYPE", "adapter_type must be seedance_official, maitoken_sdj, maitoken_kling, nskeven, maitoken, oairegbox, or xingapi")
	}
	if baseURL == "" {
		if meta, ok := GetVideoAdapterCatalogItem(adapterType); ok {
			baseURL = meta.DefaultBaseURL
		}
	}

	return adapter.TestConnection(ctx, VideoAccountCredentials{
		AccountID:   input.AccountID,
		AdapterType: adapterType,
		BaseURL:     baseURL,
		APIKey:      apiKey,
		Extra:       mergedExtra,
	})
}

func (s *MediaAccountService) TestByID(ctx context.Context, id int64) (*MediaAccountTestResult, error) {
	if s.repo == nil {
		return nil, infraerrors.InternalServer("MEDIA_ACCOUNT_REPO_UNAVAILABLE", "media account repository is not available")
	}
	acc, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, ErrMediaAccountNotFound
	}
	apiKey, err := s.decryptAPIKey(acc.APIKeyEncrypted)
	if err != nil {
		return nil, infraerrors.InternalServer("DECRYPT_KEY_FAILED", "failed to decrypt stored api_key")
	}
	creds := VideoAccountCredentials{
		AccountID:   acc.ID,
		AdapterType: acc.AdapterType,
		BaseURL:     acc.BaseURL,
		APIKey:      apiKey,
		Extra:       cloneAnyMap(acc.Extra),
	}
	if strings.EqualFold(acc.Modality, MediaModalityAudio) {
		audioAdapter := s.GetAudioAdapter(acc.AdapterType)
		if audioAdapter == nil {
			return nil, infraerrors.BadRequest("INVALID_ADAPTER_TYPE", "unsupported audio adapter type: "+acc.AdapterType)
		}
		return audioAdapter.TestConnection(ctx, creds)
	}
	if strings.EqualFold(acc.Modality, MediaModalityImage) {
		imgAdapter := s.GetImageAdapter(acc.AdapterType)
		if imgAdapter == nil {
			return nil, infraerrors.BadRequest("INVALID_ADAPTER_TYPE", "unsupported image adapter type: "+acc.AdapterType)
		}
		return imgAdapter.TestConnection(ctx, creds)
	}
	adapter := s.GetAdapter(acc.AdapterType)
	if adapter == nil {
		return nil, infraerrors.BadRequest("INVALID_ADAPTER_TYPE", "unsupported adapter type: "+acc.AdapterType)
	}
	return adapter.TestConnection(ctx, creds)
}

// SelectCandidates 按 priority ASC + 同级 weight 加权随机 + 并发上限 + 冷却过滤生成候选供应商账号队列。
func (s *MediaAccountService) SelectCandidates(ctx context.Context, logicalModel, resolution string) ([]VideoDispatchCandidate, error) {
	return s.SelectCandidatesForGroup(ctx, logicalModel, resolution, MediaGroupScope{})
}

// SelectCandidatesForGroup 按分组隔离规则生成候选视频供应商账号队列。
func (s *MediaAccountService) SelectCandidatesForGroup(ctx context.Context, logicalModel, resolution string, scope MediaGroupScope) ([]VideoDispatchCandidate, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	accounts, err := s.repo.ListAllByModality(ctx, MediaModalityVideo)
	if err != nil {
		return nil, err
	}
	accounts = filterMediaAccountsByGroupScope(accounts, scope)
	if len(accounts) == 0 {
		return nil, nil
	}

	ids := make([]int64, 0, len(accounts))
	for _, acc := range accounts {
		ids = append(ids, acc.ID)
	}
	activeCounts, _ := s.repo.CountActiveTasksByAccountIDs(ctx, ids)

	now := time.Now().UTC()
	targetModel := strings.ToLower(strings.TrimSpace(logicalModel))
	targetRes := strings.ToLower(strings.TrimSpace(resolution))

	eligible := make([]VideoDispatchCandidate, 0, len(accounts))
	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		if acc.TempUnschedulableUntil != nil && now.Before(*acc.TempUnschedulableUntil) {
			continue
		}
		active := activeCounts[acc.ID]
		if acc.ConcurrencyLimit > 0 && active >= acc.ConcurrencyLimit {
			continue
		}

		binding, matched := findEnabledBinding(acc.SupportedModels, targetModel, targetRes)
		if !matched {
			continue
		}
		adapter := s.GetAdapter(acc.AdapterType)
		if adapter == nil {
			continue
		}
		apiKey, decErr := s.decryptAPIKey(acc.APIKeyEncrypted)
		if decErr != nil || strings.TrimSpace(apiKey) == "" {
			continue
		}

		upstreamModel := strings.TrimSpace(binding.UpstreamModel)
		if upstreamModel == "" {
			upstreamModel = binding.LogicalModel
		}
		acc.ActiveTasks = active
		eligible = append(eligible, VideoDispatchCandidate{
			Account: acc,
			Binding: binding,
			Creds: VideoAccountCredentials{
				AccountID:   acc.ID,
				AdapterType: acc.AdapterType,
				BaseURL:     acc.BaseURL,
				APIKey:      apiKey,
				Extra:       cloneAnyMap(acc.Extra),
			},
			Adapter:       adapter,
			UpstreamModel: upstreamModel,
		})
	}

	return sortVideoCandidatesByPriorityAndWeight(eligible), nil
}

// GetCredentialsByAccountID 按已锁定的 media_account_id 获取解密凭证与适配器，用于轮询/下载/取消。
func (s *MediaAccountService) GetCredentialsByAccountID(ctx context.Context, accountID int64) (*MediaAccountRecord, VideoAccountCredentials, VideoUpstreamAdapter, error) {
	if s == nil || s.repo == nil || accountID <= 0 {
		return nil, VideoAccountCredentials{}, nil, ErrMediaAccountNotFound
	}
	acc, err := s.repo.GetByID(ctx, accountID)
	if err != nil {
		return nil, VideoAccountCredentials{}, nil, err
	}
	if acc == nil {
		return nil, VideoAccountCredentials{}, nil, ErrMediaAccountNotFound
	}
	adapter := s.GetAdapter(acc.AdapterType)
	if adapter == nil {
		return nil, VideoAccountCredentials{}, nil, fmt.Errorf("video adapter %q not registered", acc.AdapterType)
	}
	apiKey, err := s.decryptAPIKey(acc.APIKeyEncrypted)
	if err != nil {
		return nil, VideoAccountCredentials{}, nil, fmt.Errorf("decrypt media account api_key: %w", err)
	}
	return acc, VideoAccountCredentials{
		AccountID:   acc.ID,
		AdapterType: acc.AdapterType,
		BaseURL:     acc.BaseURL,
		APIKey:      apiKey,
		Extra:       cloneAnyMap(acc.Extra),
	}, adapter, nil
}

func (s *MediaAccountService) RecordSubmitSuccess(ctx context.Context, accountID int64) {
	if s == nil || s.repo == nil || accountID <= 0 {
		return
	}
	_ = s.repo.MarkUsed(ctx, accountID, time.Now().UTC())
}

func (s *MediaAccountService) RecordSubmitFailure(ctx context.Context, accountID int64, upErr *UpstreamVideoError) {
	if s == nil || s.repo == nil || accountID <= 0 || upErr == nil {
		return
	}
	var cooldownUntil *time.Time
	reason := ""
	if upErr.ShouldCooldown {
		cd := defaultMediaAccountCooldown
		if upErr.RetryAfterSeconds > 60 {
			cd = time.Duration(upErr.RetryAfterSeconds) * time.Second
		}
		t := time.Now().UTC().Add(cd)
		cooldownUntil = &t
		reason = fmt.Sprintf("HTTP %d: %s", upErr.HTTPStatus, upErr.Code)
	}
	errMsg := upErr.Error()
	if len(errMsg) > 500 {
		errMsg = errMsg[:500]
	}
	_ = s.repo.MarkErrorAndCooldown(ctx, accountID, errMsg, cooldownUntil, reason)
}

// ListActiveCatalogVideoModels 聚合全部活跃可调度视频账号暴露的脱敏视频模型目录。
func (s *MediaAccountService) ListActiveCatalogVideoModels(ctx context.Context) ([]CatalogMediaModel, error) {
	return s.ListActiveCatalogVideoModelsForGroup(ctx, MediaGroupScope{})
}

// ListActiveCatalogVideoModelsForGroup 按分组隔离规则聚合活跃视频账号暴露的脱敏视频模型目录。
func (s *MediaAccountService) ListActiveCatalogVideoModelsForGroup(ctx context.Context, scope MediaGroupScope) ([]CatalogMediaModel, error) {
	if s == nil || s.repo == nil {
		return []CatalogMediaModel{}, nil
	}
	accounts, err := s.repo.ListAllByModality(ctx, MediaModalityVideo)
	if err != nil {
		return nil, err
	}
	return AggregateActiveVideoCatalogModels(filterMediaAccountsByGroupScope(accounts, scope)), nil
}

// HasModelConfigured 判断给定逻辑模型是否在活跃视频账号池中配置（用于支持自定义逻辑模型路由判定）。
func (s *MediaAccountService) HasModelConfigured(ctx context.Context, logicalModel string) bool {
	if s == nil || s.repo == nil {
		return false
	}
	target := strings.ToLower(strings.TrimSpace(logicalModel))
	if target == "" {
		return false
	}
	accounts, err := s.repo.ListAllByModality(ctx, MediaModalityVideo)
	if err != nil {
		return false
	}
	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		if _, ok := findEnabledBinding(acc.SupportedModels, target, ""); ok {
			return true
		}
	}
	return false
}

// SelectImageCandidates 按 priority ASC + 同级 weight 加权随机 + 并发上限 + 冷却过滤生成图片候选账号队列。
func (s *MediaAccountService) SelectImageCandidates(ctx context.Context, logicalModel, resolutionTier string) ([]ImageDispatchCandidate, error) {
	sel, err := s.SelectImageCandidatesWithStatus(ctx, logicalModel, resolutionTier)
	if err != nil {
		return nil, err
	}
	return sel.Candidates, nil
}

// SelectImageCandidatesWithStatus 在选号的同时返回池内健康账号总数与满并发账号数，供调度层在全满并发时自动排队而非退单。
func (s *MediaAccountService) SelectImageCandidatesWithStatus(ctx context.Context, logicalModel, resolutionTier string) (ImageDispatchSelection, error) {
	return s.SelectImageCandidatesWithStatusForGroup(ctx, logicalModel, resolutionTier, MediaGroupScope{})
}

// SelectImageCandidatesWithStatusForGroup 按分组隔离规则筛选候选图片账号，并返回池内健康/满并发统计以支撑满并发自动入列排队。
func (s *MediaAccountService) SelectImageCandidatesWithStatusForGroup(ctx context.Context, logicalModel, resolutionTier string, scope MediaGroupScope) (ImageDispatchSelection, error) {
	var result ImageDispatchSelection
	if s == nil || s.repo == nil {
		return result, nil
	}
	accounts, err := s.repo.ListAllByModality(ctx, MediaModalityImage)
	if err != nil {
		return result, err
	}
	accounts = filterMediaAccountsByGroupScope(accounts, scope)
	if len(accounts) == 0 {
		return result, nil
	}

	ids := make([]int64, 0, len(accounts))
	for _, acc := range accounts {
		ids = append(ids, acc.ID)
	}
	activeCounts, _ := s.repo.CountActiveTasksByAccountIDs(ctx, ids)

	now := time.Now().UTC()
	targetModel := strings.ToLower(strings.TrimSpace(logicalModel))
	targetTier := normalizeSeedreamTierLabel(resolutionTier)
	if IsMidjourneyImageModel(targetModel) {
		// Midjourney V9 账号支持首轮 1K 四宫格与二阶段 4K 放大，不因 AllowedResolutions 仅含 1K 而误过滤
		targetTier = ""
	}

	eligible := make([]ImageDispatchCandidate, 0, len(accounts))
	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		if acc.TempUnschedulableUntil != nil && now.Before(*acc.TempUnschedulableUntil) {
			continue
		}
		binding, matched := findEnabledBinding(acc.SupportedModels, targetModel, targetTier)
		if !matched {
			continue
		}
		adapter := s.GetImageAdapter(acc.AdapterType)
		if adapter == nil {
			continue
		}
		apiKey, decErr := s.decryptAPIKey(acc.APIKeyEncrypted)
		if decErr != nil || strings.TrimSpace(apiKey) == "" {
			continue
		}

		result.TotalHealthyAccounts++
		active := activeCounts[acc.ID]
		if acc.ConcurrencyLimit > 0 && active >= acc.ConcurrencyLimit {
			result.BusyHealthyAccounts++
			continue
		}

		upstreamModel := strings.TrimSpace(binding.UpstreamModel)
		if upstreamModel == "" {
			upstreamModel = binding.LogicalModel
		}
		acc.ActiveTasks = active
		eligible = append(eligible, ImageDispatchCandidate{
			Account: acc,
			Binding: binding,
			Creds: VideoAccountCredentials{
				AccountID:   acc.ID,
				AdapterType: acc.AdapterType,
				BaseURL:     acc.BaseURL,
				APIKey:      apiKey,
				Extra:       cloneAnyMap(acc.Extra),
			},
			Adapter:       adapter,
			UpstreamModel: upstreamModel,
		})
	}

	result.Candidates = sortImageCandidatesByPriorityAndWeight(eligible)
	return result, nil
}

// CheckLockedImageAccount 检查二阶段锁号目标图片账号的健康状态与实时并发（绝不切换到其他账号）。
func (s *MediaAccountService) CheckLockedImageAccount(ctx context.Context, accountID int64, logicalModel string) (LockedImageAccountCheck, error) {
	if s == nil || s.repo == nil || accountID <= 0 {
		return LockedImageAccountCheck{Reason: "not_found"}, nil
	}
	acc, err := s.repo.GetByID(ctx, accountID)
	if err != nil {
		return LockedImageAccountCheck{}, err
	}
	if acc == nil {
		return LockedImageAccountCheck{Reason: "not_found"}, nil
	}
	if acc.Status != MediaAccountStatusActive {
		return LockedImageAccountCheck{Reason: "disabled"}, nil
	}
	if !acc.Schedulable {
		return LockedImageAccountCheck{Reason: "unschedulable"}, nil
	}
	now := time.Now().UTC()
	if acc.TempUnschedulableUntil != nil && now.Before(*acc.TempUnschedulableUntil) {
		return LockedImageAccountCheck{Reason: "cooldown"}, nil
	}
	adapter := s.GetImageAdapter(acc.AdapterType)
	if adapter == nil {
		return LockedImageAccountCheck{Reason: "adapter_missing"}, nil
	}
	apiKey, decErr := s.decryptAPIKey(acc.APIKeyEncrypted)
	if decErr != nil || strings.TrimSpace(apiKey) == "" {
		return LockedImageAccountCheck{Reason: "decrypt_failed"}, nil
	}

	active, cntErr := s.repo.CountActiveTasksByAccountID(ctx, acc.ID)
	if cntErr != nil {
		return LockedImageAccountCheck{}, cntErr
	}
	if acc.ConcurrencyLimit > 0 && active >= acc.ConcurrencyLimit {
		return LockedImageAccountCheck{Busy: true}, nil
	}

	upstreamModel := logicalModel
	var matchedBinding MediaAccountModelBinding
	if binding, ok := findEnabledBinding(acc.SupportedModels, logicalModel, ""); ok {
		matchedBinding = binding
		if strings.TrimSpace(binding.UpstreamModel) != "" {
			upstreamModel = strings.TrimSpace(binding.UpstreamModel)
		}
	}
	accCopy := *acc
	accCopy.ActiveTasks = active
	return LockedImageAccountCheck{
		Candidate: &ImageDispatchCandidate{
			Account: accCopy,
			Binding: matchedBinding,
			Creds: VideoAccountCredentials{
				AccountID:   acc.ID,
				AdapterType: acc.AdapterType,
				BaseURL:     acc.BaseURL,
				APIKey:      apiKey,
				Extra:       cloneAnyMap(acc.Extra),
			},
			Adapter:       adapter,
			UpstreamModel: upstreamModel,
		},
	}, nil
}

// GetImageCredentialsByAccountID 按已锁定的 media_account_id 获取解密凭证与图片适配器。
func (s *MediaAccountService) GetImageCredentialsByAccountID(ctx context.Context, accountID int64) (*MediaAccountRecord, VideoAccountCredentials, ImageUpstreamAdapter, error) {
	if s == nil || s.repo == nil || accountID <= 0 {
		return nil, VideoAccountCredentials{}, nil, ErrMediaAccountNotFound
	}
	acc, err := s.repo.GetByID(ctx, accountID)
	if err != nil {
		return nil, VideoAccountCredentials{}, nil, err
	}
	if acc == nil {
		return nil, VideoAccountCredentials{}, nil, ErrMediaAccountNotFound
	}
	adapter := s.GetImageAdapter(acc.AdapterType)
	if adapter == nil {
		return nil, VideoAccountCredentials{}, nil, fmt.Errorf("image adapter %q not registered", acc.AdapterType)
	}
	apiKey, err := s.decryptAPIKey(acc.APIKeyEncrypted)
	if err != nil {
		return nil, VideoAccountCredentials{}, nil, fmt.Errorf("decrypt media account api_key: %w", err)
	}
	return acc, VideoAccountCredentials{
		AccountID:   acc.ID,
		AdapterType: acc.AdapterType,
		BaseURL:     acc.BaseURL,
		APIKey:      apiKey,
		Extra:       cloneAnyMap(acc.Extra),
	}, adapter, nil
}

// ListActiveCatalogImageModels 聚合全部活跃可调度图片账号暴露的脱敏图片模型目录。
func (s *MediaAccountService) ListActiveCatalogImageModels(ctx context.Context) ([]CatalogMediaModel, error) {
	return s.ListActiveCatalogImageModelsForGroup(ctx, MediaGroupScope{})
}

// ListActiveCatalogImageModelsForGroup 按分组隔离规则聚合活跃可调度图片账号暴露的脱敏图片模型目录。
func (s *MediaAccountService) ListActiveCatalogImageModelsForGroup(ctx context.Context, scope MediaGroupScope) ([]CatalogMediaModel, error) {
	if s == nil || s.repo == nil {
		return []CatalogMediaModel{}, nil
	}
	accounts, err := s.repo.ListAllByModality(ctx, MediaModalityImage)
	if err != nil {
		return nil, err
	}
	return AggregateActiveImageCatalogModels(filterMediaAccountsByGroupScope(accounts, scope)), nil
}

// HasImageModelConfigured 判断给定逻辑模型是否在活跃图片账号池中配置。
func (s *MediaAccountService) HasImageModelConfigured(ctx context.Context, logicalModel string) bool {
	return s.HasImageModelConfiguredForGroup(ctx, logicalModel, MediaGroupScope{})
}

// HasImageModelConfiguredForGroup 按分组隔离规则判断给定逻辑模型是否在活跃图片账号池中配置。
func (s *MediaAccountService) HasImageModelConfiguredForGroup(ctx context.Context, logicalModel string, scope MediaGroupScope) bool {
	if s == nil || s.repo == nil {
		return false
	}
	target := strings.ToLower(strings.TrimSpace(logicalModel))
	if target == "" {
		return false
	}
	accounts, err := s.repo.ListAllByModality(ctx, MediaModalityImage)
	if err != nil {
		return false
	}
	accounts = filterMediaAccountsByGroupScope(accounts, scope)
	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		if _, ok := findEnabledBinding(acc.SupportedModels, target, ""); ok {
			return true
		}
	}
	return false
}

// PreviewImageAccountPricing 返回指定图片逻辑模型最高优先级活跃账号的 rate_multiplier 与 pricing_override。
func (s *MediaAccountService) PreviewImageAccountPricing(ctx context.Context, logicalModel, resolutionTier string) (float64, map[string]any) {
	if s == nil || s.repo == nil {
		return 1.0, nil
	}
	cands, err := s.SelectImageCandidates(ctx, logicalModel, resolutionTier)
	if err != nil || len(cands) == 0 {
		return 1.0, nil
	}
	return cands[0].Account.RateMultiplier, cands[0].Account.PricingOverride
}

// SelectAudioCandidates 按 priority ASC + 同级 weight 加权随机 + 并发上限 + 冷却过滤生成音频候选账号队列。
func (s *MediaAccountService) SelectAudioCandidates(ctx context.Context, logicalModel string) ([]AudioDispatchCandidate, error) {
	return s.SelectAudioCandidatesForGroup(ctx, logicalModel, MediaGroupScope{})
}

// SelectAudioCandidatesForGroup 按分组隔离规则生成音频候选账号队列。
func (s *MediaAccountService) SelectAudioCandidatesForGroup(ctx context.Context, logicalModel string, scope MediaGroupScope) ([]AudioDispatchCandidate, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	accounts, err := s.repo.ListAllByModality(ctx, MediaModalityAudio)
	if err != nil {
		return nil, err
	}
	accounts = filterMediaAccountsByGroupScope(accounts, scope)
	if len(accounts) == 0 {
		return nil, nil
	}

	ids := make([]int64, 0, len(accounts))
	for _, acc := range accounts {
		ids = append(ids, acc.ID)
	}
	activeCounts, _ := s.repo.CountActiveTasksByAccountIDs(ctx, ids)

	now := time.Now().UTC()
	targetModel := strings.ToLower(strings.TrimSpace(logicalModel))

	eligible := make([]AudioDispatchCandidate, 0, len(accounts))
	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		if acc.TempUnschedulableUntil != nil && now.Before(*acc.TempUnschedulableUntil) {
			continue
		}
		active := activeCounts[acc.ID]
		if acc.ConcurrencyLimit > 0 && active >= acc.ConcurrencyLimit {
			continue
		}

		binding, matched := findEnabledBinding(acc.SupportedModels, targetModel, "")
		if !matched {
			continue
		}
		adapter := s.GetAudioAdapter(acc.AdapterType)
		if adapter == nil {
			continue
		}
		apiKey, decErr := s.decryptAPIKey(acc.APIKeyEncrypted)
		if decErr != nil || strings.TrimSpace(apiKey) == "" {
			continue
		}
		upstreamModel := strings.TrimSpace(binding.UpstreamModel)
		if upstreamModel == "" {
			upstreamModel = binding.LogicalModel
		}
		acc.ActiveTasks = active
		eligible = append(eligible, AudioDispatchCandidate{
			Account: acc,
			Binding: binding,
			Creds: VideoAccountCredentials{
				AccountID:   acc.ID,
				AdapterType: acc.AdapterType,
				BaseURL:     acc.BaseURL,
				APIKey:      apiKey,
			},
			Adapter:       adapter,
			UpstreamModel: upstreamModel,
		})
	}

	return sortAudioCandidatesByPriorityAndWeight(eligible), nil
}

// GetAudioCredentialsByAccountID 按已锁定的 media_account_id 获取解密凭证与音频适配器。
func (s *MediaAccountService) GetAudioCredentialsByAccountID(ctx context.Context, accountID int64) (*MediaAccountRecord, VideoAccountCredentials, AudioUpstreamAdapter, error) {
	if s == nil || s.repo == nil || accountID <= 0 {
		return nil, VideoAccountCredentials{}, nil, ErrMediaAccountNotFound
	}
	acc, err := s.repo.GetByID(ctx, accountID)
	if err != nil {
		return nil, VideoAccountCredentials{}, nil, err
	}
	if acc == nil {
		return nil, VideoAccountCredentials{}, nil, ErrMediaAccountNotFound
	}
	adapter := s.GetAudioAdapter(acc.AdapterType)
	if adapter == nil {
		return nil, VideoAccountCredentials{}, nil, fmt.Errorf("audio adapter %q not registered", acc.AdapterType)
	}
	apiKey, err := s.decryptAPIKey(acc.APIKeyEncrypted)
	if err != nil {
		return nil, VideoAccountCredentials{}, nil, fmt.Errorf("decrypt media account api_key: %w", err)
	}
	return acc, VideoAccountCredentials{
		AccountID:   acc.ID,
		AdapterType: acc.AdapterType,
		BaseURL:     acc.BaseURL,
		APIKey:      apiKey,
	}, adapter, nil
}

// ListActiveCatalogAudioModels 聚合全部活跃可调度音频账号暴露的脱敏音频模型目录。
func (s *MediaAccountService) ListActiveCatalogAudioModels(ctx context.Context) ([]CatalogMediaModel, error) {
	return s.ListActiveCatalogAudioModelsForGroup(ctx, MediaGroupScope{})
}

// ListActiveCatalogAudioModelsForGroup 按分组隔离规则聚合活跃音频账号暴露的脱敏音频模型目录。
func (s *MediaAccountService) ListActiveCatalogAudioModelsForGroup(ctx context.Context, scope MediaGroupScope) ([]CatalogMediaModel, error) {
	if s == nil || s.repo == nil {
		return []CatalogMediaModel{}, nil
	}
	accounts, err := s.repo.ListAllByModality(ctx, MediaModalityAudio)
	if err != nil {
		return nil, err
	}
	return AggregateActiveAudioCatalogModels(filterMediaAccountsByGroupScope(accounts, scope)), nil
}

// HasAudioModelConfigured 判断给定逻辑模型是否在活跃音频账号池中配置。
func (s *MediaAccountService) HasAudioModelConfigured(ctx context.Context, logicalModel string) bool {
	if s == nil || s.repo == nil {
		return false
	}
	target := strings.ToLower(strings.TrimSpace(logicalModel))
	if target == "" {
		return false
	}
	accounts, err := s.repo.ListAllByModality(ctx, MediaModalityAudio)
	if err != nil {
		return false
	}
	for _, acc := range accounts {
		if acc.Status != MediaAccountStatusActive || !acc.Schedulable {
			continue
		}
		if _, ok := findEnabledBinding(acc.SupportedModels, target, ""); ok {
			return true
		}
	}
	return false
}

// PreviewAudioAccountPricing 返回指定音频逻辑模型最高优先级活跃账号的 rate_multiplier 与 pricing_override。
func (s *MediaAccountService) PreviewAudioAccountPricing(ctx context.Context, logicalModel string) (float64, map[string]any) {
	if s == nil || s.repo == nil {
		return 1.0, nil
	}
	cands, err := s.SelectAudioCandidates(ctx, logicalModel)
	if err != nil || len(cands) == 0 {
		return 1.0, nil
	}
	return cands[0].Account.RateMultiplier, cands[0].Account.PricingOverride
}

// PreviewAccountPricing 返回指定逻辑模型最高优先级活跃账号的 rate_multiplier 与 pricing_override，用于精准报价。
func (s *MediaAccountService) PreviewAccountPricing(ctx context.Context, logicalModel, resolution string) (float64, map[string]any) {
	if s == nil || s.repo == nil {
		return 1.0, nil
	}
	cands, err := s.SelectCandidates(ctx, logicalModel, resolution)
	if err != nil || len(cands) == 0 {
		return 1.0, nil
	}
	return cands[0].Account.RateMultiplier, cands[0].Account.PricingOverride
}

func (s *MediaAccountService) encryptAPIKey(plain string) (string, string, error) {
	masked := maskSecret(plain)
	if s.encryptor == nil {
		return plain, masked, nil
	}
	enc, err := s.encryptor.Encrypt(plain)
	if err != nil {
		return "", "", infraerrors.InternalServer("ENCRYPT_KEY_FAILED", "failed to encrypt api_key")
	}
	return enc, masked, nil
}

func (s *MediaAccountService) decryptAPIKey(encrypted string) (string, error) {
	enc := strings.TrimSpace(encrypted)
	if enc == "" {
		return "", nil
	}
	if s.encryptor == nil {
		return enc, nil
	}
	return s.encryptor.Decrypt(enc)
}

func resolveAdapterDefaults(modality, adapterType string) (string, []string, error) {
	switch strings.ToLower(strings.TrimSpace(modality)) {
	case MediaModalityImage:
		meta, ok := GetImageAdapterCatalogItem(adapterType)
		if !ok {
			return "", nil, infraerrors.BadRequest("INVALID_ADAPTER_TYPE", "adapter_type must be maitoken, maitoken_seedream_eco, openai_images, oairegbox, or midjourney_discord for image modality")
		}
		return meta.DefaultBaseURL, meta.DefaultModels, nil
	case MediaModalityAudio:
		meta, ok := GetAudioAdapterCatalogItem(adapterType)
		if !ok {
			return "", nil, infraerrors.BadRequest("INVALID_ADAPTER_TYPE", "adapter_type must be maitoken or apimart for audio modality")
		}
		return meta.DefaultBaseURL, meta.DefaultModels, nil
	default:
		meta, ok := GetVideoAdapterCatalogItem(adapterType)
		if !ok {
			return "", nil, infraerrors.BadRequest("INVALID_ADAPTER_TYPE", "adapter_type must be seedance_official, maitoken_sdj, maitoken_kling, nskeven, maitoken, oairegbox, or xingapi")
		}
		return meta.DefaultBaseURL, meta.DefaultModels, nil
	}
}

func resolveDefaultUpstreamModelForAdapter(modality, adapterType, logicalModel string) string {
	normModality := strings.ToLower(strings.TrimSpace(modality))
	normLogical := strings.ToLower(strings.TrimSpace(logicalModel))
	if normModality == MediaModalityImage {
		if meta, ok := GetImageAdapterCatalogItem(adapterType); ok {
			if mapped, ok := meta.DefaultUpstreamModels[normLogical]; ok && mapped != "" {
				return mapped
			}
		}
		return logicalModel
	}
	if normModality == MediaModalityVideo {
		if strings.EqualFold(strings.TrimSpace(adapterType), VideoAdapterMaiTokenSDJ) {
			if mapped, ok := DefaultSDJUpstreamModelForLogical(logicalModel); ok {
				return mapped
			}
		}
		if strings.EqualFold(strings.TrimSpace(adapterType), VideoAdapterNSKeven) {
			if meta, ok := GetVideoAdapterCatalogItem(VideoAdapterNSKeven); ok {
				if mapped, ok := meta.DefaultUpstreamModels[normLogical]; ok && mapped != "" {
					return mapped
				}
			}
		}
	}
	return logicalModel
}

func resolveDefaultResolutionsForAdapter(modality, adapterType, logicalModel string) []string {
	normModality := strings.ToLower(strings.TrimSpace(modality))
	normLogical := strings.ToLower(strings.TrimSpace(logicalModel))
	if normModality == MediaModalityImage {
		if meta, ok := GetImageAdapterCatalogItem(adapterType); ok {
			if res, ok := meta.DefaultModelResolutions[normLogical]; ok && len(res) > 0 {
				return copyVideoStrings(res)
			}
		}
		if spec, ok := GetBuiltinImageModelSpec(logicalModel); ok {
			return copyVideoStrings(spec.Resolutions)
		}
		return nil
	}
	if normModality == MediaModalityAudio {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(adapterType), VideoAdapterMaiTokenSDJ) {
		if res, ok := DefaultSDJResolutionsForLogical(logicalModel); ok {
			return res
		}
	}
	if spec, ok := GetBuiltinVideoModelSpec(logicalModel); ok {
		return copyVideoStrings(spec.Resolutions)
	}
	return nil
}

func normalizeMediaAccountBindingsForModality(modality, adapterType string, input []MediaAccountModelBinding, defaultModels []string) []MediaAccountModelBinding {
	normModality := strings.ToLower(strings.TrimSpace(modality))
	isImage := normModality == MediaModalityImage
	if len(input) == 0 && len(defaultModels) > 0 {
		out := make([]MediaAccountModelBinding, 0, len(defaultModels))
		for _, m := range defaultModels {
			out = append(out, MediaAccountModelBinding{
				LogicalModel:       m,
				UpstreamModel:      resolveDefaultUpstreamModelForAdapter(normModality, adapterType, m),
				AllowedResolutions: resolveDefaultResolutionsForAdapter(normModality, adapterType, m),
				Enabled:            true,
			})
		}
		return out
	}

	seen := make(map[string]struct{}, len(input))
	out := make([]MediaAccountModelBinding, 0, len(input))
	for _, item := range input {
		logical := strings.ToLower(strings.TrimSpace(item.LogicalModel))
		if logical == "" {
			continue
		}
		if _, dup := seen[logical]; dup {
			continue
		}
		seen[logical] = struct{}{}
		upstream := strings.TrimSpace(item.UpstreamModel)
		if upstream == "" {
			upstream = resolveDefaultUpstreamModelForAdapter(normModality, adapterType, logical)
		}
		resSet := make(map[string]struct{}, len(item.AllowedResolutions))
		resList := make([]string, 0, len(item.AllowedResolutions))
		for _, r := range item.AllowedResolutions {
			rn := strings.TrimSpace(r)
			if isImage {
				rn = normalizeSeedreamTierLabel(rn)
			} else {
				rn = strings.ToLower(rn)
			}
			if rn == "" {
				continue
			}
			key := strings.ToLower(rn)
			if _, ok := resSet[key]; !ok {
				resSet[key] = struct{}{}
				resList = append(resList, rn)
			}
		}
		if len(resList) == 0 && normModality == MediaModalityVideo && strings.EqualFold(strings.TrimSpace(adapterType), VideoAdapterMaiTokenSDJ) {
			if defaultRes, ok := DefaultSDJResolutionsForLogical(logical); ok {
				resList = defaultRes
			}
		}
		out = append(out, MediaAccountModelBinding{
			LogicalModel:       logical,
			UpstreamModel:      upstream,
			AllowedResolutions: resList,
			Enabled:            item.Enabled,
		})
	}
	return out
}

func sortImageCandidatesByPriorityAndWeight(in []ImageDispatchCandidate) []ImageDispatchCandidate {
	if len(in) <= 1 {
		return in
	}
	sort.SliceStable(in, func(i, j int) bool {
		if in[i].Account.Priority != in[j].Account.Priority {
			return in[i].Account.Priority < in[j].Account.Priority
		}
		return in[i].Account.ID < in[j].Account.ID
	})

	out := make([]ImageDispatchCandidate, 0, len(in))
	for i := 0; i < len(in); {
		j := i + 1
		for j < len(in) && in[j].Account.Priority == in[i].Account.Priority {
			j++
		}
		bucket := make([]ImageDispatchCandidate, j-i)
		copy(bucket, in[i:j])
		for len(bucket) > 0 {
			totalWeight := 0
			for _, c := range bucket {
				w := c.Account.Weight
				if w < 1 {
					w = 1
				}
				totalWeight += w
			}
			pick := rand.IntN(totalWeight)
			chosenIdx := 0
			for idx, c := range bucket {
				w := c.Account.Weight
				if w < 1 {
					w = 1
				}
				if pick < w {
					chosenIdx = idx
					break
				}
				pick -= w
			}
			out = append(out, bucket[chosenIdx])
			bucket = append(bucket[:chosenIdx], bucket[chosenIdx+1:]...)
		}
		i = j
	}
	return out
}

func sortAudioCandidatesByPriorityAndWeight(in []AudioDispatchCandidate) []AudioDispatchCandidate {
	if len(in) <= 1 {
		return in
	}
	sort.SliceStable(in, func(i, j int) bool {
		if in[i].Account.Priority != in[j].Account.Priority {
			return in[i].Account.Priority < in[j].Account.Priority
		}
		return in[i].Account.ID < in[j].Account.ID
	})

	out := make([]AudioDispatchCandidate, 0, len(in))
	for i := 0; i < len(in); {
		j := i + 1
		for j < len(in) && in[j].Account.Priority == in[i].Account.Priority {
			j++
		}
		bucket := make([]AudioDispatchCandidate, j-i)
		copy(bucket, in[i:j])
		for len(bucket) > 0 {
			totalWeight := 0
			for _, c := range bucket {
				w := c.Account.Weight
				if w < 1 {
					w = 1
				}
				totalWeight += w
			}
			pick := rand.IntN(totalWeight)
			chosenIdx := 0
			for idx, c := range bucket {
				w := c.Account.Weight
				if w < 1 {
					w = 1
				}
				if pick < w {
					chosenIdx = idx
					break
				}
				pick -= w
			}
			out = append(out, bucket[chosenIdx])
			bucket = append(bucket[:chosenIdx], bucket[chosenIdx+1:]...)
		}
		i = j
	}
	return out
}

func canonicalBuiltinMediaModelID(modelID string) string {
	if spec, ok := GetBuiltinVideoModelSpec(modelID); ok {
		return spec.ID
	}
	if spec, ok := GetBuiltinImageModelSpec(modelID); ok {
		return spec.ID
	}
	if spec, ok := GetBuiltinAudioModelSpec(modelID); ok {
		return spec.ID
	}
	return ""
}

func findEnabledBinding(bindings []MediaAccountModelBinding, logicalModel, resolution string) (MediaAccountModelBinding, bool) {
	// 1. 精确逻辑模型 ID 优先匹配
	for _, b := range bindings {
		if !b.Enabled {
			continue
		}
		if !strings.EqualFold(b.LogicalModel, logicalModel) {
			continue
		}
		if resolution != "" && len(b.AllowedResolutions) > 0 && !videoStringsContainsIgnoreCase(b.AllowedResolutions, resolution) {
			continue
		}
		return b, true
	}
	// 2. 内置模型规范别名回退匹配（如 seedance-2.5 <-> doubao-seedance-2-5-260628、doubao-seedream-5-5 <-> seedream-5.5）
	targetCanonical := canonicalBuiltinMediaModelID(logicalModel)
	if targetCanonical == "" {
		return MediaAccountModelBinding{}, false
	}
	for _, b := range bindings {
		if !b.Enabled {
			continue
		}
		if canonicalBuiltinMediaModelID(b.LogicalModel) != targetCanonical {
			continue
		}
		if resolution != "" && len(b.AllowedResolutions) > 0 && !videoStringsContainsIgnoreCase(b.AllowedResolutions, resolution) {
			continue
		}
		return b, true
	}
	return MediaAccountModelBinding{}, false
}

// sortVideoCandidatesByPriorityAndWeight 按 priority 升序分组，同优先级内按 weight 无放回加权随机排序。
func sortVideoCandidatesByPriorityAndWeight(in []VideoDispatchCandidate) []VideoDispatchCandidate {
	if len(in) <= 1 {
		return in
	}
	sort.SliceStable(in, func(i, j int) bool {
		if in[i].Account.Priority != in[j].Account.Priority {
			return in[i].Account.Priority < in[j].Account.Priority
		}
		return in[i].Account.ID < in[j].Account.ID
	})

	out := make([]VideoDispatchCandidate, 0, len(in))
	for i := 0; i < len(in); {
		j := i + 1
		for j < len(in) && in[j].Account.Priority == in[i].Account.Priority {
			j++
		}
		bucket := make([]VideoDispatchCandidate, j-i)
		copy(bucket, in[i:j])
		for len(bucket) > 0 {
			totalWeight := 0
			for _, c := range bucket {
				w := c.Account.Weight
				if w < 1 {
					w = 1
				}
				totalWeight += w
			}
			pick := rand.IntN(totalWeight)
			chosenIdx := 0
			for idx, c := range bucket {
				w := c.Account.Weight
				if w < 1 {
					w = 1
				}
				if pick < w {
					chosenIdx = idx
					break
				}
				pick -= w
			}
			out = append(out, bucket[chosenIdx])
			bucket = append(bucket[:chosenIdx], bucket[chosenIdx+1:]...)
		}
		i = j
	}
	return out
}

func nonNilAnyMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
