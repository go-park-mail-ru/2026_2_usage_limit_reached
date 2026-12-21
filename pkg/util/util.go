package util

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
)

func GetUserIDFromContext(ctx context.Context) *uuid.UUID {
	user, ok := middleware.UserInfoFromContext(ctx)
	if !ok || user == nil {
		return nil
	}

	id := user.ID
	return &id
}

func EqualPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func EscapeLike(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

func StringPointer(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func ParseOptionalInt16(value string) *int16 {
	if value == "" {
		return nil
	}
	parsed, err := strconv.ParseInt(value, 10, 16)
	if err != nil {
		return nil
	}
	result := int16(parsed)
	return &result
}
