package usecase

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/abema/go-mp4"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/google/uuid"

	_ "golang.org/x/image/webp"
	_ "image/jpeg"
	_ "image/png"
)

var (
	ErrUnsupportedMediaType = errors.New("unsupported media type")
	ErrMediaTooLarge        = errors.New("media too large")
	ErrTooManyPendingMedia  = errors.New("too many pending media")
	ErrRangeNotSatisfiable  = errors.New("range not satisfiable")
)

const (
	mediaKeyPrefix     = "posts"
	mediaDeleteTimeout = 5 * time.Second
	mediaSniffSize     = 512
)

type MediaStorage interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

type mediaFormat struct {
	attachmentType dto.AttachmentType
	contentType    string
	ext            string
}

var imageFormats = map[string]mediaFormat{
	"jpeg": {attachmentType: dto.AttachmentTypeImage, contentType: "image/jpeg", ext: ".jpg"},
	"png":  {attachmentType: dto.AttachmentTypeImage, contentType: "image/png", ext: ".png"},
	"webp": {attachmentType: dto.AttachmentTypeImage, contentType: "image/webp", ext: ".webp"},
}

var contentFormats = map[string]mediaFormat{
	"video/mp4":       {attachmentType: dto.AttachmentTypeVideo, contentType: "video/mp4", ext: ".mp4"},
	"audio/mpeg":      {attachmentType: dto.AttachmentTypeAudio, contentType: "audio/mpeg", ext: ".mp3"},
	"application/pdf": {attachmentType: dto.AttachmentTypeFile, contentType: "application/pdf", ext: ".pdf"},
	"application/zip": {attachmentType: dto.AttachmentTypeFile, contentType: "application/zip", ext: ".zip"},
}

var allowedMp4Codecs = map[string]bool{
	"avc1": true,
	"avc3": true,
	"mp4a": true,
}

type RangeNotSatisfiableError struct {
	Size int64
}

func (e *RangeNotSatisfiableError) Error() string {
	return fmt.Sprintf("range not satisfiable: file size %d", e.Size)
}

func (e *RangeNotSatisfiableError) Unwrap() error {
	return ErrRangeNotSatisfiable
}

// Переводит AttachmentRange в (offset, length) для MediaStorage.
func ResolveRange(rng *dto.AttachmentRange, size int64) (offset, length int64) {
	if rng == nil {
		return 0, -1
	}

	if rng.Unsatisfiable {
		return -1, 0
	}

	if rng.Start < 0 {
		n := -rng.Start
		if n > size {
			n = size
		}
		return size - n, -1
	}

	if rng.Start >= size {
		return -1, 0
	}

	if rng.End < 0 || rng.End >= size {
		return rng.Start, -1
	}

	if rng.End < rng.Start {
		return -1, 0
	}

	return rng.Start, rng.End - rng.Start + 1
}

func (uc *ContentUsecase) UploadAttachment(ctx context.Context, userID *uuid.UUID, upload dto.AttachmentUpload) (*dto.Attachment, error) {
	if userID == nil {
		return nil, fmt.Errorf("upload attachment: %w", ErrUnauthorized)
	}

	format, filename, err := uc.validateUpload(ctx, *userID, upload)
	if err != nil {
		return nil, fmt.Errorf("upload attachment: %w", err)
	}

	created, err := uc.storeAttachment(ctx, *userID, upload, format, filename)
	if err != nil {
		return nil, fmt.Errorf("upload attachment: %w", err)
	}

	return &dto.Attachment{
		ID:        created.ID,
		MediaType: created.MediaType,
		MimeType:  format.contentType,
		Name:      filename,
		SizeBytes: upload.Size,
	}, nil
}

func (uc *ContentUsecase) validateUpload(ctx context.Context, userID uuid.UUID, upload dto.AttachmentUpload) (mediaFormat, string, error) {
	if upload.Size <= 0 {
		return mediaFormat{}, "", fmt.Errorf("empty file: %w", ErrValidation)
	}

	filename, err := cleanFilename(upload.Filename, uc.attLimits.MaxFilenameLen)
	if err != nil {
		return mediaFormat{}, "", err
	}

	pending, err := uc.repo.CountPendingMedia(ctx, userID)
	if err != nil {
		return mediaFormat{}, "", err
	}
	if int(pending) >= uc.attLimits.MaxPendingMedia {
		return mediaFormat{}, "", fmt.Errorf("%w: %d pending files, limit %d",
			ErrTooManyPendingMedia, pending, uc.attLimits.MaxPendingMedia)
	}

	format, err := sniffMedia(upload.File)
	if err != nil {
		return mediaFormat{}, "", err
	}

	if format.attachmentType == dto.AttachmentTypeVideo {
		if err := validateMp4Codecs(upload.File); err != nil {
			return mediaFormat{}, "", err
		}
	}

	if upload.Size > uc.maxAttachmentSize(format.attachmentType) {
		return mediaFormat{}, "", fmt.Errorf("file is too large: %w", ErrMediaTooLarge)
	}

	return format, filename, nil
}

func (uc *ContentUsecase) storeAttachment(ctx context.Context, userID uuid.UUID, upload dto.AttachmentUpload, format mediaFormat, filename string) (models.Media, error) {
	key := path.Join(mediaKeyPrefix, userID.String(), uuid.NewString()+format.ext)
	if err := uc.media.Put(ctx, key, upload.File, upload.Size, format.contentType); err != nil {
		return models.Media{}, fmt.Errorf("put media: %w", err)
	}

	created, err := uc.repo.CreateMedia(ctx, models.Media{
		AuthorID:  userID,
		MediaType: format.attachmentType,
		MimeType:  format.contentType,
		MediaKey:  key,
		Filename:  filename,
		SizeBytes: upload.Size,
	})
	if err != nil {
		if delErr := uc.deleteMediaObject(ctx, key); delErr != nil {
			return models.Media{}, errors.Join(mapRepoError("create media", err), delErr)
		}
		return models.Media{}, mapRepoError("create media", err)
	}

	return created, nil
}

func (uc *ContentUsecase) OpenAttachment(ctx context.Context, userID *uuid.UUID, id uuid.UUID, rng *dto.AttachmentRange) (*dto.AttachmentStream, error) {
	tiers, err := uc.accessibleTiers(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("open attachment: %w", err)
	}

	stored, err := uc.repo.GetMediaForAccess(ctx, userID, tiers, id)
	if err != nil {
		return nil, mapRepoError("open attachment", err)
	}

	offset, length := ResolveRange(rng, stored.SizeBytes)
	if offset < 0 {
		return nil, fmt.Errorf("open attachment: %w", &RangeNotSatisfiableError{Size: stored.SizeBytes})
	}

	body, err := uc.media.Open(ctx, stored.MediaKey, offset, length)
	if err != nil {
		return nil, fmt.Errorf("open attachment: %w", err)
	}

	return &dto.AttachmentStream{
		Attachment: &dto.Attachment{
			ID:        stored.ID,
			MediaType: stored.MediaType,
			MimeType:  stored.MimeType,
			Name:      stored.Filename,
			SizeBytes: stored.SizeBytes,
		},
		Body:   body,
		Offset: offset,
		Length: length,
	}, nil
}

func (uc *ContentUsecase) maxAttachmentSize(t dto.AttachmentType) int64 {
	switch t {
	case dto.AttachmentTypeImage:
		return uc.attLimits.MaxImageSize
	case dto.AttachmentTypeVideo:
		return uc.attLimits.MaxVideoSize
	case dto.AttachmentTypeAudio:
		return uc.attLimits.MaxAudioSize
	default:
		return uc.attLimits.MaxFileSize
	}
}

// Определяет формат по содержимому файла, а не по заявленным клиентом данным
func sniffMedia(file io.ReadSeeker) (mediaFormat, error) {
	if _, name, err := image.DecodeConfig(file); err == nil {
		format, ok := imageFormats[name]
		if !ok {
			return mediaFormat{}, fmt.Errorf("sniff media: %w", ErrUnsupportedMediaType)
		}

		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return mediaFormat{}, fmt.Errorf("sniff media: rewind: %w", err)
		}

		return format, nil
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return mediaFormat{}, fmt.Errorf("sniff media: rewind: %w", err)
	}

	buf := make([]byte, mediaSniffSize)
	n, err := io.ReadFull(file, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return mediaFormat{}, fmt.Errorf("sniff media: read header: %w", err)
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return mediaFormat{}, fmt.Errorf("sniff media: rewind: %w", err)
	}

	header := buf[:n]
	if format, ok := contentFormats[http.DetectContentType(header)]; ok {
		return format, nil
	}

	if format, ok := sniffHeader(header); ok {
		return format, nil
	}

	return mediaFormat{}, fmt.Errorf("sniff media: %w", ErrUnsupportedMediaType)
}

func sniffHeader(header []byte) (mediaFormat, bool) {
	if isMP3Header(header) {
		return contentFormats["audio/mpeg"], true
	}

	if bytes.HasPrefix(header, []byte("PK\x05\x06")) {
		return contentFormats["application/zip"], true
	}

	return mediaFormat{}, false
}

func isMP3Header(header []byte) bool {
	if len(header) < 4 || header[0] != 0xFF || header[1]&0xE0 != 0xE0 {
		return false
	}

	version := (header[1] >> 3) & 0x03
	layer := (header[1] >> 1) & 0x03
	bitrate := header[2] >> 4
	sampleRate := (header[2] >> 2) & 0x03

	return version != 0x01 &&
		layer != 0x00 &&
		bitrate != 0x00 && bitrate != 0x0F &&
		sampleRate != 0x03
}

// Пути до таблицы описаний дорожек внутри MP4
var stsdPaths = []mp4.BoxPath{{
	mp4.BoxTypeMoov(),
	mp4.BoxTypeTrak(),
	mp4.BoxTypeMdia(),
	mp4.BoxTypeMinf(),
	mp4.BoxTypeStbl(),
	mp4.BoxTypeStsd(),
}}

func validateMp4Codecs(file io.ReadSeeker) error {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("validate mp4: rewind: %w", err)
	}

	boxes, err := mp4.ExtractBoxes(file, nil, stsdPaths)
	if err != nil {
		return fmt.Errorf("validate mp4: %w: %w", ErrUnsupportedMediaType, err)
	}

	var codecs []string
	for _, box := range boxes {
		payload, err := readBoxPayload(file, box)
		if err != nil {
			return fmt.Errorf("validate mp4: %w: %w", ErrUnsupportedMediaType, err)
		}

		codecs = append(codecs, parseStsdEntries(payload)...)
	}

	if len(codecs) == 0 {
		return fmt.Errorf("validate mp4: %w: no sample entries", ErrUnsupportedMediaType)
	}

	for _, codec := range codecs {
		if !allowedMp4Codecs[codec] {
			return fmt.Errorf("validate mp4: %w: codec %q", ErrUnsupportedMediaType, codec)
		}
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("validate mp4: rewind: %w", err)
	}

	return nil
}

func readBoxPayload(file io.ReadSeeker, box *mp4.BoxInfo) ([]byte, error) {
	if box.Size < box.HeaderSize {
		return nil, fmt.Errorf("invalid box size %d", box.Size)
	}

	if _, err := box.SeekToPayload(file); err != nil {
		return nil, err
	}

	payload := make([]byte, box.Size-box.HeaderSize)
	if _, err := io.ReadFull(file, payload); err != nil {
		return nil, err
	}

	return payload, nil
}

func parseStsdEntries(payload []byte) []string {
	const (
		headerLen = 8
		entryHead = 8
	)

	if len(payload) < headerLen {
		return nil
	}

	entries := make([]string, 0, 2)
	for offset := headerLen; offset+entryHead <= len(payload); {
		size := int(binary.BigEndian.Uint32(payload[offset : offset+4]))
		if size < entryHead || offset+size > len(payload) {
			break
		}

		entries = append(entries, string(payload[offset+4:offset+entryHead]))
		offset += size
	}

	return entries
}

func cleanFilename(raw string, maxLen int) (string, error) {
	if strings.ContainsRune(raw, '\x00') {
		return "", fmt.Errorf("filename contains a null byte: %w", ErrValidation)
	}
	filename := strings.TrimSpace(path.Base(strings.ReplaceAll(raw, "\\", "/")))
	if filename == "" || filename == "." || filename == "/" {
		return "", fmt.Errorf("filename is empty: %w", ErrValidation)
	}

	if runes := []rune(filename); len(runes) > maxLen {
		filename = string(runes[:maxLen])
	}

	return filename, nil
}

func (uc *ContentUsecase) deleteMediaObject(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mediaDeleteTimeout)
	defer cancel()

	return uc.media.Delete(ctx, key)
}

func (uc *ContentUsecase) deleteDetachedMedia(ctx context.Context, keys []string) {
	for _, key := range keys {
		if err := uc.deleteMediaObject(ctx, key); err != nil && uc.logger != nil {
			uc.logger.ErrorContext(ctx, "delete detached media error",
				slog.String("key", key),
				slog.String("error", err.Error()),
			)
		}
	}
}
