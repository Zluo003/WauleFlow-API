package midjourney

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

type discordUploadSlotRequest struct {
	Files []discordUploadSlotFile `json:"files"`
}

type discordUploadSlotFile struct {
	ID       int    `json:"id"`
	Filename string `json:"filename"`
	FileSize int64  `json:"file_size"`
}

type discordUploadSlotResponse struct {
	Attachments []discordUploadSlotAttachment `json:"attachments"`
}

type discordUploadSlotAttachment struct {
	ID             int    `json:"id"`
	UploadURL      string `json:"upload_url"`
	UploadFilename string `json:"upload_filename"`
}

// uploadReferenceImages 将一组公网参考图 URL 上传至当前 Discord 频道，返回 Discord CDN URL 列表。
// 当直传外链参考图被 Midjourney 拒绝或账号显式开启 UploadRefToDiscord 时调用。
func (r *restClient) uploadReferenceImages(ctx context.Context, imageURLs []string) ([]string, error) {
	if len(imageURLs) == 0 {
		return nil, nil
	}
	uploaded := make([]string, 0, len(imageURLs))
	for _, rawURL := range imageURLs {
		cdnURL, err := r.uploadSingleReferenceImage(ctx, rawURL)
		if err != nil {
			return nil, err
		}
		uploaded = append(uploaded, cdnURL)
	}
	return uploaded, nil
}

// uploadSingleReferenceImage 执行完整的 Discord 频道附件上传三步曲：
//  1. 通过当前账号代理下载原始参考图并校验体积与图片 MIME；
//  2. 调用 POST /channels/{channel_id}/attachments 申请预签名上传地址；
//  3. PUT 二进制至 upload_url（绝不附带 Discord Authorization），再发送临时消息拿到 cdn.discordapp.com URL。
func (r *restClient) uploadSingleReferenceImage(ctx context.Context, imageURL string) (string, error) {
	data, mimeType, err := r.downloadReferenceBytes(ctx, imageURL)
	if err != nil {
		return "", err
	}

	ext := extensionForImageMIME(mimeType)
	filename := fmt.Sprintf("ref_%s.%s", strings.ReplaceAll(uuid.NewString(), "-", "")[:12], ext)

	// 第 1 步：向 Discord 申请附件上传槽。
	slotPath := fmt.Sprintf("/channels/%s/attachments", url.PathEscape(r.creds.ChannelID))
	slotReq := discordUploadSlotRequest{
		Files: []discordUploadSlotFile{
			{
				ID:       0,
				Filename: filename,
				FileSize: int64(len(data)),
			},
		},
	}
	status, header, body, err := r.doDiscordJSON(ctx, http.MethodPost, slotPath, slotReq, true)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", r.classifyHTTPError(status, header, body)
	}

	var slotResp discordUploadSlotResponse
	if err := json.Unmarshal(body, &slotResp); err != nil || len(slotResp.Attachments) == 0 {
		return "", &ProtocolError{
			Code:       "MJ_UPLOAD_SLOT_INVALID",
			Message:    "Discord 附件上传槽响应无效",
			HTTPStatus: http.StatusBadGateway,
		}
	}
	slot := slotResp.Attachments[0]
	if strings.TrimSpace(slot.UploadURL) == "" || strings.TrimSpace(slot.UploadFilename) == "" {
		return "", &ProtocolError{
			Code:       "MJ_UPLOAD_SLOT_INVALID",
			Message:    "Discord 未返回有效的 upload_url 或 upload_filename",
			HTTPStatus: http.StatusBadGateway,
		}
	}

	// 第 2 步：PUT 图片二进制至预签名 upload_url（严禁携带 Discord Token）。
	if err := r.putAttachmentBinary(ctx, slot.UploadURL, mimeType, data); err != nil {
		return "", err
	}

	// 第 3 步：在目标频道发送携带该附件的临时消息，提取稳定的 cdn.discordapp.com URL。
	msgPath := fmt.Sprintf("/channels/%s/messages", url.PathEscape(r.creds.ChannelID))
	msgPayload := map[string]any{
		"content": "",
		"attachments": []map[string]any{
			{
				"id":                "0",
				"filename":          filename,
				"uploaded_filename": slot.UploadFilename,
			},
		},
	}
	status, header, body, err = r.doDiscordJSON(ctx, http.MethodPost, msgPath, msgPayload, true)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return "", r.classifyHTTPError(status, header, body)
	}

	var sentMsg discordMessage
	if err := json.Unmarshal(body, &sentMsg); err != nil {
		return "", &ProtocolError{
			Code:       "MJ_UPLOAD_MESSAGE_INVALID",
			Message:    "解析 Discord 附件消息响应失败",
			HTTPStatus: http.StatusBadGateway,
		}
	}
	att := pickMessageImageAttachment(&sentMsg)
	if att == nil || strings.TrimSpace(att.URL) == "" {
		return "", &ProtocolError{
			Code:       "MJ_UPLOAD_URL_MISSING",
			Message:    "Discord 附件消息未返回可用的图片 URL",
			HTTPStatus: http.StatusBadGateway,
		}
	}
	return strings.TrimSpace(att.URL), nil
}

func (r *restClient) downloadReferenceBytes(ctx context.Context, imageURL string) ([]byte, string, error) {
	if err := validateReferenceURL(imageURL); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(imageURL), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", discordBrowserUserAgent)
	req.Header.Set("Accept", "image/*,*/*;q=0.8")

	//nolint:gosec // 信任边界：imageURL 已经由 validateReferenceURL 校验协议为 http/https，来自网关 OSS 预签名链接。
	resp, err := r.downloadClient.Do(req)
	if err != nil {
		return nil, "", &ProtocolError{
			Code:       "MJ_REF_DOWNLOAD_ERROR",
			Message:    "下载参考图失败: " + r.redact(err.Error()),
			HTTPStatus: http.StatusBadGateway,
			Transient:  true,
			Sentinel:   ErrReferenceImageFailed,
		}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, "", &ProtocolError{
			Code:       "MJ_REF_DOWNLOAD_HTTP_ERROR",
			Message:    fmt.Sprintf("下载参考图返回 HTTP %d", resp.StatusCode),
			HTTPStatus: resp.StatusCode,
			Sentinel:   ErrReferenceImageFailed,
		}
	}

	limit := r.maxRefBytes
	if limit <= 0 {
		limit = defaultMaxRefUploadBytes
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", &ProtocolError{
			Code:       "MJ_REF_DOWNLOAD_READ_ERROR",
			Message:    "读取参考图失败: " + r.redact(err.Error()),
			HTTPStatus: http.StatusBadGateway,
			Transient:  true,
			Sentinel:   ErrReferenceImageFailed,
		}
	}
	if len(data) == 0 {
		return nil, "", &ProtocolError{
			Code:       "MJ_REF_EMPTY",
			Message:    "参考图内容为空",
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrReferenceImageFailed,
		}
	}
	if int64(len(data)) > limit {
		return nil, "", &ProtocolError{
			Code:       "MJ_REF_TOO_LARGE",
			Message:    fmt.Sprintf("参考图体积超过上限 (%d bytes)", limit),
			HTTPStatus: http.StatusRequestEntityTooLarge,
			Sentinel:   ErrReferenceImageFailed,
		}
	}
	mimeType := normalizeImageMIME(resp.Header.Get("Content-Type"), data)
	if mimeType == "" {
		return nil, "", &ProtocolError{
			Code:       "MJ_REF_INVALID_MIME",
			Message:    "参考图不是有效的图片格式",
			HTTPStatus: http.StatusBadRequest,
			Sentinel:   ErrReferenceImageFailed,
		}
	}
	return data, mimeType, nil
}

func (r *restClient) putAttachmentBinary(ctx context.Context, uploadURL string, mimeType string, data []byte) error {
	if err := validateReferenceURL(uploadURL); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, strings.TrimSpace(uploadURL), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mimeType)
	req.Header.Set("User-Agent", discordBrowserUserAgent)
	req.ContentLength = int64(len(data))

	//nolint:gosec // 信任边界：uploadURL 由 Discord 官方 /attachments 接口返回并经 validateReferenceURL 校验，请求不携带任何敏感认证头。
	resp, err := r.downloadClient.Do(req)
	if err != nil {
		return &ProtocolError{
			Code:       "MJ_UPLOAD_PUT_NETWORK_ERROR",
			Message:    "上传参考图至 Discord 附件存储失败: " + r.redact(err.Error()),
			HTTPStatus: http.StatusBadGateway,
			Transient:  true,
		}
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, defaultMaxErrorBodyBytes))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &ProtocolError{
			Code:       fmt.Sprintf("MJ_UPLOAD_PUT_HTTP_%d", resp.StatusCode),
			Message:    fmt.Sprintf("上传参考图返回 HTTP %d", resp.StatusCode),
			HTTPStatus: resp.StatusCode,
			Transient:  resp.StatusCode >= 500,
		}
	}
	return nil
}

func extensionForImageMIME(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/jpeg", "image/jpg":
		return "jpg"
	case "image/webp":
		return "webp"
	case "image/gif":
		return "gif"
	default:
		return "png"
	}
}
