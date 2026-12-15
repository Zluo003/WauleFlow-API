package service

import (
	"context"
	"errors"
	"path"
	"strings"
)

const asyncImageOSSOutputPrefix = "transit/outputs/async_images/"

// ossBackedImageStorage 将原版 Sub2API 异步生图接口（ImageStorage）桥接至统一阿里云 OSS（OSSStorageService）。
// 严格遵守零 DeleteObject 原则：仅通过 PutOutputObject 写入 transit/outputs/ 并签发下行加速直链。
type ossBackedImageStorage struct {
	ossService *OSSStorageService
}

func newOSSBackedImageStorage(ossService *OSSStorageService) ImageStorage {
	if ossService == nil {
		return nil
	}
	return &ossBackedImageStorage{ossService: ossService}
}

func normalizeAsyncImageOSSObjectKey(rawKey string) (string, error) {
	trimmed := strings.TrimSpace(rawKey)
	trimmed = strings.ReplaceAll(trimmed, "\\", "/")
	trimmed = strings.TrimLeft(trimmed, "/")
	if trimmed == "" {
		return "", errors.New("async image storage object key is empty")
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." || cleaned == "/" || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") || cleaned == ".." {
		return "", errors.New("invalid async image storage object key")
	}
	if strings.HasPrefix(cleaned, "transit/outputs/") {
		return cleaned, nil
	}
	return asyncImageOSSOutputPrefix + strings.TrimPrefix(cleaned, "async_images/"), nil
}

func (s *ossBackedImageStorage) Save(ctx context.Context, key, contentType string, data []byte) (string, error) {
	if s == nil || s.ossService == nil {
		return "", errors.New("oss storage service is unavailable")
	}
	objectKey, err := normalizeAsyncImageOSSObjectKey(key)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "image/png"
	}
	if _, err := s.ossService.PutOutputObject(ctx, objectKey, contentType, data); err != nil {
		return "", err
	}
	presigned, err := s.ossService.PresignDownlinkGet(ctx, objectKey, 0)
	if err != nil {
		return "", err
	}
	if presigned == nil || strings.TrimSpace(presigned.URL) == "" {
		return "", errors.New("failed to presign oss downlink url for async image")
	}
	return presigned.URL, nil
}
