package usecase

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/stretchr/testify/require"
)

// ftypPayload — major brand isom и compatible brands isom/iso2/mp41:
// по ним http.DetectContentType распознаёт файл как video/mp4
const ftypPayload = "isom\x00\x00\x02\x00isomiso2mp41"

func buildBox(boxType string, payload []byte) []byte {
	box := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(box[0:4], uint32(len(box)))
	copy(box[4:8], boxType)
	copy(box[8:], payload)

	return box
}

func buildStsd(codecs ...string) []byte {
	payload := make([]byte, 8)
	binary.BigEndian.PutUint32(payload[4:8], uint32(len(codecs)))

	for _, codec := range codecs {
		entry := make([]byte, 8)
		binary.BigEndian.PutUint32(entry[0:4], uint32(len(entry)))
		copy(entry[4:8], codec)
		payload = append(payload, entry...)
	}

	return buildBox("stsd", payload)
}

func buildMp4(codecs ...string) []byte {
	stbl := buildBox("stbl", buildStsd(codecs...))
	minf := buildBox("minf", stbl)
	mdia := buildBox("mdia", minf)
	trak := buildBox("trak", mdia)
	moov := buildBox("moov", trak)

	return append(buildBox("ftyp", []byte(ftypPayload)), moov...)
}

func TestValidateMp4Codecs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		codecs  []string
		wantErr bool
	}{
		{name: "h264 video", codecs: []string{"avc1"}},
		{name: "h264 video with in-stream params", codecs: []string{"avc3"}},
		{name: "h264 video and aac audio", codecs: []string{"avc1", "mp4a"}},
		{name: "audio only", codecs: []string{"mp4a"}},
		{name: "hevc video", codecs: []string{"hvc1"}, wantErr: true},
		{name: "av1 video", codecs: []string{"av01"}, wantErr: true},
		{name: "hevc with aac", codecs: []string{"hev1", "mp4a"}, wantErr: true},
		{name: "no sample entries", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateMp4Codecs(bytes.NewReader(buildMp4(tt.codecs...)))

			if tt.wantErr {
				require.ErrorIs(t, err, ErrUnsupportedMediaType)

				return
			}
			require.NoError(t, err)
		})
	}
}

func TestValidateMp4Codecs_BrokenFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data []byte
	}{
		{name: "not a container at all", data: []byte("definitely not an mp4")},
		{name: "truncated moov", data: buildMp4("avc1")[:20]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateMp4Codecs(bytes.NewReader(tt.data))

			require.ErrorIs(t, err, ErrUnsupportedMediaType)
		})
	}
}

func TestSniffMedia_VideoReachesCodecValidation(t *testing.T) {
	t.Parallel()

	file := buildMp4("avc1", "mp4a")

	format, err := sniffMedia(bytes.NewReader(file))

	require.NoError(t, err)
	require.Equal(t, dto.AttachmentTypeVideo, format.attachmentType)
	require.Equal(t, "video/mp4", format.contentType)
	require.NoError(t, validateMp4Codecs(bytes.NewReader(file)))
}

func TestSniffMedia_VideoWithUnsupportedCodecIsRejected(t *testing.T) {
	t.Parallel()

	format, err := sniffMedia(bytes.NewReader(buildMp4("hvc1")))

	require.NoError(t, err)
	require.Equal(t, dto.AttachmentTypeVideo, format.attachmentType)
	require.ErrorIs(t, validateMp4Codecs(bytes.NewReader(buildMp4("hvc1"))), ErrUnsupportedMediaType)
}
