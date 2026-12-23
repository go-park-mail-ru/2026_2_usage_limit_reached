package cursor_test

import (
	"encoding/base64"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/cursor"
	"github.com/stretchr/testify/require"
)

func TestCodec_EncodeDecode(t *testing.T) {
	t.Parallel()

	codec := cursor.Codec[int]{
		Kind:  "number",
		Valid: func(v *int) bool { return *v >= 0 },
	}

	raw, err := codec.Encode(nil)
	require.NoError(t, err)
	require.Nil(t, raw)

	negative := -1
	raw, err = codec.Encode(&negative)
	require.ErrorIs(t, err, cursor.ErrInvalidCursor)
	require.Nil(t, raw)

	value := 42
	raw, err = codec.Encode(&value)
	require.NoError(t, err)
	require.NotNil(t, raw)

	got, err := codec.Decode(*raw)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, value, *got)

	got, err = codec.Decode("")
	require.NoError(t, err)
	require.Nil(t, got)
}

func TestCodec_DecodeInvalid(t *testing.T) {
	t.Parallel()

	codec := cursor.Codec[int]{
		Kind:  "number",
		Valid: func(v *int) bool { return *v >= 0 },
	}
	encodeRaw := func(s string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(s))
	}

	tests := []struct {
		name string
		raw  string
	}{
		{name: "invalid base64", raw: "%%%not-base64%%%"},
		{name: "invalid json", raw: encodeRaw("not-json")},
		{name: "wrong kind", raw: encodeRaw(`{"kind":"other","payload":1}`)},
		{name: "unknown cursor field", raw: encodeRaw(`{"kind":"number","payload":1,"extra":true}`)},
		{name: "invalid payload", raw: encodeRaw(`{"kind":"number","payload":"not-a-number"}`)},
		{name: "valid(false) payload", raw: encodeRaw(`{"kind":"number","payload":-5}`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := codec.Decode(tt.raw)
			require.ErrorIs(t, err, cursor.ErrInvalidCursor)
			require.Nil(t, got)
		})
	}
}

func TestCodec_StrictPayloadUnmarshal(t *testing.T) {
	t.Parallel()

	type payload struct {
		Value int `json:"value"`
	}
	codec := cursor.Codec[payload]{
		Kind:  "struct",
		Valid: func(p *payload) bool { return p.Value > 0 },
	}

	validPayload, err := codec.Encode(&payload{Value: 1})
	require.NoError(t, err)
	got, err := codec.Decode(*validPayload)
	require.NoError(t, err)
	require.Equal(t, 1, got.Value)

	withUnknown := base64.RawURLEncoding.EncodeToString([]byte(`{"kind":"struct","payload":{"value":1,"unknown":2}}`))
	got, err = codec.Decode(withUnknown)
	require.ErrorIs(t, err, cursor.ErrInvalidCursor)
	require.Nil(t, got)
}

func TestCodec_EncodeMarshalPayloadError(t *testing.T) {
	t.Parallel()

	codec := cursor.Codec[chan int]{
		Kind:  "channel",
		Valid: func(*chan int) bool { return true },
	}
	value := make(chan int)
	raw, err := codec.Encode(&value)
	require.Error(t, err)
	require.Contains(t, err.Error(), "marshal cursor payload")
	require.Nil(t, raw)
}
