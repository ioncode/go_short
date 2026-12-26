package model_test

import (
	"encoding/json"
	"testing"

	"github.com/ioncode/go_short/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestURL_Normalize(t *testing.T) {
	tests := []struct {
		name  string
		input model.URL
		want  model.URL
	}{
		{
			name:  "уже нормализованный URL остаётся без изменений",
			input: "https://example.com",
			want:  "https://example.com",
		},
		{
			name:  "приведение схемы и хоста к нижнему регистру с сохранением регистра пути и query",
			input: "https://Example.COM/Docs/Install?ID=AbC",
			want:  "https://example.com/Docs/Install?ID=AbC",
		},
		{
			name:  "удаление пробелов и переводов строк по краям",
			input: "  \t\nhttps://example.com  ",
			want:  "https://example.com",
		},
		{
			name:  "пустая строка и строка из одних пробелов",
			input: "   ",
			want:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.input.Normalize()
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestURL_UnmarshalJSON(t *testing.T) {
	raw := []byte(`"  https://yandex.RU  "`)

	var got model.URL
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, model.URL("https://yandex.ru"), got)
}
