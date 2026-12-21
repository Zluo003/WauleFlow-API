package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service/midjourney"
)

const midjourneyRiskCooldownSeconds = 1800

// midjourneyBridgeClient 抽象 Midjourney Discord 协议管理器，便于适配器与单元测试解耦。
type midjourneyBridgeClient interface {
	SubmitImagine(ctx context.Context, creds midjourney.AccountCredentials, req midjourney.ImagineRequest) (string, error)
	SubmitUpscale4K(ctx context.Context, creds midjourney.AccountCredentials, req midjourney.Upscale4KRequest) (string, error)
	GetTask(taskID string) (*midjourney.BridgeTaskSnapshot, bool)
	CancelTask(taskID string)
	TestConnection(ctx context.Context, creds midjourney.AccountCredentials) (*midjourney.ConnectionTestResult, error)
	DownloadImage(ctx context.Context, creds midjourney.AccountCredentials, imageURL string) ([]byte, string, int, int, error)
	CloseAccount(accountID int64)
	Close()
}

var _ midjourneyBridgeClient = (*midjourney.Manager)(nil)

// MidjourneyImageAdapter 适配原生 Discord Gateway + Interactions v9 协议，承接 midjourney-v9 首轮 1K 四宫格生图与二阶段选图 4K 放大。
// 安全与产品铁律：
//  1. 严格通过 midjourney.SanitizePrompt 清洗提示词，剥离全部 --* 高级参数，固定走 --v 9 与 1K 首轮；
//  2. 强制通过 DownloadContent 走账号代理下载 Discord CDN 成品图并转存阿里云 OSS，绝不 forward_url 透传；
//  3. 严禁在任何日志或错误信息中输出 Discord Token，遇到人机验证立即结构化冷却账号而不尝试绕过。
type MidjourneyImageAdapter struct {
	client midjourneyBridgeClient
}

// NewMidjourneyImageAdapter 创建 Midjourney Discord 图片适配器（client 为空时自动创建默认 Manager）。
func NewMidjourneyImageAdapter(client midjourneyBridgeClient) *MidjourneyImageAdapter {
	if client == nil {
		client = midjourney.NewManager()
	}
	return &MidjourneyImageAdapter{client: client}
}

func (a *MidjourneyImageAdapter) Type() string {
	return ImageAdapterMidjourney
}

func (a *MidjourneyImageAdapter) CloseAccount(accountID int64) {
	if a == nil || a.client == nil || accountID <= 0 {
		return
	}
	a.client.CloseAccount(accountID)
}

func (a *MidjourneyImageAdapter) Close() {
	if a == nil || a.client == nil {
		return
	}
	a.client.Close()
}

func toMidjourneyAccountCredentials(creds VideoAccountCredentials) (midjourney.AccountCredentials, error) {
	token := strings.TrimSpace(creds.APIKey)
	if token == "" {
		return midjourney.AccountCredentials{}, &UpstreamVideoError{
			HTTPStatus:     http.StatusUnauthorized,
			Code:           "MIDJOURNEY_AUTH_FAILED",
			Message:        "discord token is missing",
			ShouldFailover: true,
			ShouldCooldown: true,
		}
	}
	serverID, channelID, proxyURL, err := validateAndExtractMidjourneyExtra(creds.Extra)
	if err != nil {
		return midjourney.AccountCredentials{}, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "MIDJOURNEY_INVALID_ACCOUNT_CONFIG",
			Message:        err.Error(),
			ShouldFailover: true,
			ShouldCooldown: true,
		}
	}
	return midjourney.AccountCredentials{
		AccountID: creds.AccountID,
		Token:     token,
		ServerID:  serverID,
		ChannelID: channelID,
		ProxyURL:  proxyURL,
	}, nil
}

func (a *MidjourneyImageAdapter) Submit(ctx context.Context, creds VideoAccountCredentials, spec *UnifiedImageJobSpec) (*MediaProviderSubmitResult, error) {
	if spec == nil {
		return nil, errors.New("image job spec is required")
	}
	mjCreds, err := toMidjourneyAccountCredentials(creds)
	if err != nil {
		return nil, err
	}

	if strings.EqualFold(strings.TrimSpace(spec.Action), "upscale") {
		srcMessageID := strings.TrimSpace(stringFromParams(spec.Params, "_mj_source_message_id"))
		srcFlags := intFromParams(spec.Params, "_mj_source_flags", 0)
		uCustomID := strings.TrimSpace(stringFromParams(spec.Params, "_mj_u_custom_id"))
		upscaleIdx := intFromParams(spec.Params, "_mj_upscale_index", 0)
		if srcMessageID == "" || uCustomID == "" || upscaleIdx < 1 || upscaleIdx > 4 {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_UPSCALE_PARAMS",
				Message:        "midjourney upscale requires valid source message metadata and upscale_index (1..4)",
				ShouldFailover: false,
				ShouldCooldown: false,
			}
		}
		taskID, submitErr := a.client.SubmitUpscale4K(ctx, mjCreds, midjourney.Upscale4KRequest{
			SourceMessageID: srcMessageID,
			SourceFlags:     srcFlags,
			UButtonCustomID: uCustomID,
			Index:           upscaleIdx,
		})
		if submitErr != nil {
			return nil, redactUpstreamErrorSecrets(mapMidjourneyProtocolError(submitErr), mjCreds.Token, mjCreds.ProxyURL)
		}
		return &MediaProviderSubmitResult{
			UpstreamTaskID: taskID,
			Status:         MediaTaskStatusSubmitted,
		}, nil
	}

	// 首轮四宫格生图：校验参考图、严格清洗所有 --* 参数，固定走 --v 9 与默认 1K
	if err := assertNoAssetURIs(spec.ReferenceImageURLs...); err != nil {
		return nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "INVALID_REFERENCE_IMAGE",
			Message:        err.Error(),
			ShouldFailover: false,
		}
	}
	for _, refURL := range spec.ReferenceImageURLs {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(refURL)), "data:") {
			return nil, &UpstreamVideoError{
				HTTPStatus:     http.StatusBadRequest,
				Code:           "INVALID_REFERENCE_IMAGE",
				Message:        "data: base64 uri is not supported for midjourney reference images",
				ShouldFailover: false,
			}
		}
	}

	rawPrompt := firstNonEmpty(strings.TrimSpace(spec.TranslatedPrompt), strings.TrimSpace(spec.Prompt))
	cleanedPrompt := midjourney.SanitizePrompt(rawPrompt)
	if cleanedPrompt == "" {
		return nil, &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "INVALID_PROMPT",
			Message:        "prompt is empty after stripping unsupported Midjourney flags",
			ShouldFailover: false,
		}
	}

	aspectRatio := strings.TrimSpace(firstNonEmpty(spec.Ratio, stringFromParams(spec.Params, "ratio"), stringFromParams(spec.Params, "aspect_ratio")))
	if strings.EqualFold(aspectRatio, "auto") {
		aspectRatio = ""
	}

	taskID, submitErr := a.client.SubmitImagine(ctx, mjCreds, midjourney.ImagineRequest{
		Prompt:             cleanedPrompt,
		AspectRatio:        aspectRatio,
		ReferenceImageURLs: spec.ReferenceImageURLs,
	})
	if submitErr != nil {
		return nil, redactUpstreamErrorSecrets(mapMidjourneyProtocolError(submitErr), mjCreds.Token, mjCreds.ProxyURL)
	}
	return &MediaProviderSubmitResult{
		UpstreamTaskID: taskID,
		Status:         MediaTaskStatusSubmitted,
	}, nil
}

func (a *MidjourneyImageAdapter) Poll(_ context.Context, _ VideoAccountCredentials, upstreamTaskID string, _ *UnifiedImageJobSpec) (*MediaProviderPollResult, error) {
	snap, ok := a.client.GetTask(strings.TrimSpace(upstreamTaskID))
	if !ok || snap == nil {
		return &MediaProviderPollResult{
			Status:       MediaTaskStatusFailed,
			ErrorCode:    "MIDJOURNEY_TASK_LOST",
			ErrorMessage: "midjourney task state was lost, please retry",
		}, nil
	}

	switch strings.ToLower(strings.TrimSpace(snap.Status)) {
	case midjourney.TaskStatusSucceeded:
		uButtons := make(map[string]string, len(snap.UButtons))
		for k, v := range snap.UButtons {
			if k >= 1 && k <= 4 && strings.TrimSpace(v) != "" {
				uButtons[strconv.Itoa(k)] = strings.TrimSpace(v)
			}
		}
		internalMeta := map[string]any{
			"message_id": strings.TrimSpace(snap.MessageID),
			"flags":      snap.Flags,
			"u_buttons":  uButtons,
			"action":     strings.TrimSpace(snap.Action),
		}
		return &MediaProviderPollResult{
			Status:               MediaTaskStatusSucceeded,
			Progress:             100,
			NeedsContentDownload: true,
			BillingMeta: map[string]any{
				"_mj_internal": internalMeta,
			},
		}, nil
	case midjourney.TaskStatusFailed:
		retryAfter := snap.RetryAfterSeconds
		if snap.ShouldCooldown && (snap.HTTPStatus == http.StatusUnauthorized || snap.HTTPStatus == http.StatusForbidden) && retryAfter < midjourneyRiskCooldownSeconds {
			retryAfter = midjourneyRiskCooldownSeconds
		}
		return &MediaProviderPollResult{
			Status:            MediaTaskStatusFailed,
			ErrorCode:         firstNonEmpty(strings.TrimSpace(snap.ErrorCode), "MIDJOURNEY_GENERATION_FAILED"),
			ErrorMessage:      sanitizePublicErrorText(snap.ErrorMessage, "midjourney image generation failed"),
			RetryAfterSeconds: retryAfter,
			CooldownAccount:   snap.ShouldCooldown,
			CooldownReason:    firstNonEmpty(strings.TrimSpace(snap.ErrorCode), "MIDJOURNEY_ACCOUNT_COOLDOWN"),
		}, nil
	case midjourney.TaskStatusCancelled:
		return &MediaProviderPollResult{
			Status: MediaTaskStatusCancelled,
		}, nil
	default:
		progress := snap.Progress
		if progress < 0 {
			progress = 0
		}
		if progress > 99 {
			progress = 99
		}
		return &MediaProviderPollResult{
			Status:   MediaTaskStatusRunning,
			Progress: progress,
		}, nil
	}
}

// DownloadContent 通过该账号对应的代理客户端下载 Discord CDN 成品图字节，供网关强制转存阿里云 OSS。
func (a *MidjourneyImageAdapter) DownloadContent(ctx context.Context, creds VideoAccountCredentials, upstreamTaskID string) ([]byte, string, int, int, error) {
	snap, ok := a.client.GetTask(strings.TrimSpace(upstreamTaskID))
	if !ok || snap == nil || strings.TrimSpace(snap.ImageURL) == "" {
		return nil, "", 0, 0, errors.New("midjourney output image url is unavailable")
	}
	mjCreds, err := toMidjourneyAccountCredentials(creds)
	if err != nil {
		return nil, "", 0, 0, err
	}
	data, mimeType, width, height, dlErr := a.client.DownloadImage(ctx, mjCreds, snap.ImageURL)
	if dlErr != nil {
		return nil, "", 0, 0, redactUpstreamErrorSecrets(mapMidjourneyDownloadError(dlErr), mjCreds.Token, mjCreds.ProxyURL)
	}
	if len(data) == 0 {
		return nil, "", 0, 0, errors.New("downloaded midjourney image is empty")
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "image/png"
	}
	return data, mimeType, width, height, nil
}

func (a *MidjourneyImageAdapter) Cancel(_ context.Context, _ VideoAccountCredentials, upstreamTaskID string) error {
	if a == nil || a.client == nil || strings.TrimSpace(upstreamTaskID) == "" {
		return nil
	}
	a.client.CancelTask(strings.TrimSpace(upstreamTaskID))
	return nil
}

func (a *MidjourneyImageAdapter) TestConnection(ctx context.Context, creds VideoAccountCredentials) (*MediaAccountTestResult, error) {
	start := time.Now()
	mjCreds, err := toMidjourneyAccountCredentials(creds)
	if err != nil {
		httpStatus := http.StatusBadRequest
		msg := err.Error()
		var upErr *UpstreamVideoError
		if errors.As(err, &upErr) {
			if upErr.HTTPStatus > 0 {
				httpStatus = upErr.HTTPStatus
			}
			if upErr.Message != "" {
				msg = upErr.Message
			}
		}
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  time.Since(start).Milliseconds(),
			HTTPStatus: httpStatus,
			Message:    msg,
		}, nil
	}

	res, testErr := a.client.TestConnection(ctx, mjCreds)
	if testErr != nil {
		mapped := mapMidjourneyProtocolError(testErr)
		httpStatus := http.StatusBadGateway
		msg := redactMidjourneySecrets(testErr.Error(), mjCreds.Token, mjCreds.ProxyURL)
		var upErr *UpstreamVideoError
		if errors.As(mapped, &upErr) {
			if upErr.HTTPStatus > 0 {
				httpStatus = upErr.HTTPStatus
			}
			if cleaned := redactMidjourneySecrets(upErr.Message, mjCreds.Token, mjCreds.ProxyURL); cleaned != "" {
				msg = cleaned
			}
		}
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  time.Since(start).Milliseconds(),
			HTTPStatus: httpStatus,
			Message:    msg,
		}, nil
	}
	if res == nil {
		return &MediaAccountTestResult{
			OK:         false,
			LatencyMS:  time.Since(start).Milliseconds(),
			HTTPStatus: http.StatusBadGateway,
			Message:    "empty midjourney connection test response",
		}, nil
	}
	detected := copyVideoStrings(res.DetectedModels)
	if res.OK && len(detected) == 0 {
		detected = []string{ImageModelMidjourneyV9}
	}
	return &MediaAccountTestResult{
		OK:             res.OK,
		LatencyMS:      res.LatencyMS,
		HTTPStatus:     res.HTTPStatus,
		Message:        redactMidjourneySecrets(res.Message, mjCreds.Token, mjCreds.ProxyURL),
		DetectedModels: detected,
	}, nil
}

func redactUpstreamErrorSecrets(err error, token, proxyURL string) error {
	if err == nil {
		return nil
	}
	var upErr *UpstreamVideoError
	if errors.As(err, &upErr) {
		upErr.Message = redactMidjourneySecrets(upErr.Message, token, proxyURL)
		return upErr
	}
	return errors.New(redactMidjourneySecrets(err.Error(), token, proxyURL))
}

// redactMidjourneySecrets 从返回给管理员或写入错误的文本中剥离 Discord Token 与代理明文密码。
func redactMidjourneySecrets(raw, token, proxyURL string) string {
	msg := strings.TrimSpace(raw)
	if msg == "" {
		return ""
	}
	if tok := strings.TrimSpace(token); tok != "" {
		msg = strings.ReplaceAll(msg, tok, "[REDACTED_TOKEN]")
	}
	if p := strings.TrimSpace(proxyURL); p != "" {
		if parsed, err := url.Parse(p); err == nil && parsed.User != nil {
			redacted := parsed.Redacted()
			msg = strings.ReplaceAll(msg, p, redacted)
			if pass, ok := parsed.User.Password(); ok && pass != "" {
				msg = strings.ReplaceAll(msg, pass, "[REDACTED]")
			}
		}
	}
	return msg
}

func mapMidjourneyProtocolError(err error) error {
	if err == nil {
		return nil
	}
	var upErr *UpstreamVideoError
	if errors.As(err, &upErr) {
		return upErr
	}

	var pe *midjourney.ProtocolError
	hasPE := errors.As(err, &pe)

	switch {
	case errors.Is(err, midjourney.ErrQueueFull):
		return &UpstreamVideoError{
			HTTPStatus:        http.StatusTooManyRequests,
			Code:              "MIDJOURNEY_QUEUE_FULL",
			Message:           "Midjourney job queue is currently full",
			RetryAfterSeconds: 3,
			ShouldFailover:    true,
			ShouldCooldown:    false,
			Transient:         true,
		}
	case errors.Is(err, midjourney.ErrAccountVerifyRequired):
		retryAfter := midjourneyRiskCooldownSeconds
		if hasPE && pe.RetryAfterSeconds > retryAfter {
			retryAfter = pe.RetryAfterSeconds
		}
		return &UpstreamVideoError{
			HTTPStatus:        http.StatusForbidden,
			Code:              "MIDJOURNEY_VERIFY_REQUIRED",
			Message:           "Discord account requires human verification and has been paused",
			RetryAfterSeconds: retryAfter,
			ShouldFailover:    true,
			ShouldCooldown:    true,
		}
	case errors.Is(err, midjourney.ErrAccountAuthFailed):
		retryAfter := midjourneyRiskCooldownSeconds
		if hasPE && pe.RetryAfterSeconds > retryAfter {
			retryAfter = pe.RetryAfterSeconds
		}
		return &UpstreamVideoError{
			HTTPStatus:        http.StatusUnauthorized,
			Code:              "MIDJOURNEY_AUTH_FAILED",
			Message:           "Discord account authentication failed",
			RetryAfterSeconds: retryAfter,
			ShouldFailover:    true,
			ShouldCooldown:    true,
		}
	case errors.Is(err, midjourney.ErrSubscriptionRequired):
		retryAfter := 600
		if hasPE && pe.RetryAfterSeconds > retryAfter {
			retryAfter = pe.RetryAfterSeconds
		}
		return &UpstreamVideoError{
			HTTPStatus:        http.StatusPaymentRequired,
			Code:              "MIDJOURNEY_SUBSCRIPTION_REQUIRED",
			Message:           "Midjourney subscription or quota is unavailable on this account",
			RetryAfterSeconds: retryAfter,
			ShouldFailover:    true,
			ShouldCooldown:    true,
		}
	case errors.Is(err, midjourney.ErrRateLimited):
		retryAfter := 60
		if hasPE && pe.RetryAfterSeconds > 0 {
			retryAfter = pe.RetryAfterSeconds
		}
		return &UpstreamVideoError{
			HTTPStatus:        http.StatusTooManyRequests,
			Code:              "MIDJOURNEY_RATE_LIMITED",
			Message:           "Discord rate limited, retrying on another account",
			RetryAfterSeconds: retryAfter,
			ShouldFailover:    true,
			ShouldCooldown:    true,
			Transient:         true,
		}
	case errors.Is(err, midjourney.ErrPromptModerated):
		msg := "prompt was rejected by Midjourney moderation"
		if hasPE && strings.TrimSpace(pe.Message) != "" {
			msg = sanitizePublicErrorText(pe.Message, msg)
		}
		return &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "PROMPT_MODERATED",
			Message:        msg,
			ShouldFailover: false,
			ShouldCooldown: false,
		}
	case errors.Is(err, midjourney.ErrInvalidPrompt), errors.Is(err, midjourney.ErrInvalidUpscaleRequest):
		msg := err.Error()
		if hasPE && strings.TrimSpace(pe.Message) != "" {
			msg = pe.Message
		}
		return &UpstreamVideoError{
			HTTPStatus:     http.StatusBadRequest,
			Code:           "INVALID_UPSTREAM_PARAMETERS",
			Message:        sanitizePublicErrorText(msg, "invalid midjourney request parameters"),
			ShouldFailover: false,
			ShouldCooldown: false,
		}
	case errors.Is(err, midjourney.ErrCommandNotFound):
		return &UpstreamVideoError{
			HTTPStatus:        http.StatusBadGateway,
			Code:              "MIDJOURNEY_COMMAND_NOT_FOUND",
			Message:           "Midjourney imagine command was not found in target server",
			RetryAfterSeconds: 300,
			ShouldFailover:    true,
			ShouldCooldown:    true,
		}
	}

	if hasPE {
		status := pe.HTTPStatus
		if status <= 0 {
			status = http.StatusBadGateway
		}
		return &UpstreamVideoError{
			HTTPStatus:        status,
			Code:              firstNonEmpty(strings.TrimSpace(pe.Code), "MIDJOURNEY_PROTOCOL_ERROR"),
			Message:           sanitizePublicErrorText(pe.Message, "midjourney upstream error"),
			RetryAfterSeconds: pe.RetryAfterSeconds,
			ShouldFailover:    pe.ShouldFailover,
			ShouldCooldown:    pe.ShouldCooldown,
			Transient:         pe.Transient,
		}
	}

	return &UpstreamVideoError{
		HTTPStatus:     http.StatusBadGateway,
		Code:           "MIDJOURNEY_UPSTREAM_ERROR",
		Message:        sanitizePublicErrorText(err.Error(), "midjourney upstream error"),
		ShouldFailover: true,
		ShouldCooldown: true,
		Transient:      true,
	}
}

func mapMidjourneyDownloadError(err error) error {
	if err == nil {
		return nil
	}
	var pe *midjourney.ProtocolError
	if errors.As(err, &pe) {
		return &UpstreamVideoError{
			HTTPStatus:        pe.HTTPStatus,
			Code:              firstNonEmpty(pe.Code, "MIDJOURNEY_DOWNLOAD_FAILED"),
			Message:           sanitizePublicErrorText(pe.Message, "failed to download generated image"),
			RetryAfterSeconds: pe.RetryAfterSeconds,
			Transient:         pe.Transient || pe.HTTPStatus == 0 || pe.HTTPStatus == http.StatusTooManyRequests || pe.HTTPStatus >= 500,
		}
	}
	return &UpstreamVideoError{
		HTTPStatus: http.StatusBadGateway,
		Code:       "MIDJOURNEY_DOWNLOAD_FAILED",
		Message:    fmt.Sprintf("failed to download generated image: %s", sanitizePublicErrorText(err.Error(), "network error")),
		Transient:  true,
	}
}
