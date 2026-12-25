package service_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/ioncode/go_short/internal/model"
	"github.com/ioncode/go_short/internal/repository"
	"github.com/ioncode/go_short/internal/service"
)

type MockSiteRepository struct {
}

func TestMapShortner_Short(t *testing.T) {

	repo := repository.NewMapRepository("test_storage.json")
	t.Cleanup(func() {
		_ = repo.Close()
		_ = os.RemoveAll("test_storage.json")
	})
	_, _ = repo.StoreSite(context.Background(), model.Site{
		URL:      "ya.ru",
		ShortURL: "123",
	})
	tests := []struct {
		name    string
		r       service.SiteRepository
		URL     model.URL
		want    model.ShortURL
		wantErr bool
	}{
		{
			name:    "Service with existing site",
			URL:     "ya.ru",
			want:    "123",
			wantErr: false,
			r:       repo,
		},
		//todo add new sites after refactoring string generation for mocking
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := service.NewShortner(tt.r, nil)
			got, gotErr := s.Short(context.Background(), tt.URL, model.User{ID: uuid.MustParse("f2a2f7ef-bfd5-44be-ba21-fc91af79733e")})
			if gotErr != nil && !errors.Is(gotErr, repository.ErrSiteExists) {
				if !tt.wantErr {
					t.Errorf("Short() failed: %v", gotErr)
				}
				return
			}
			if tt.wantErr {
				t.Fatal("Short() succeeded unexpectedly")
			}
			if got != tt.want {
				t.Errorf("Short() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMapShortner_Get(t *testing.T) {
	repo := repository.NewMapRepository("test_storage.json")
	t.Cleanup(func() {
		_ = repo.Close()
		_ = os.RemoveAll("test_storage.json")
	})
	site := model.Site{
		URL:      "ya.ru",
		ShortURL: "123",
	}
	_, _ = repo.StoreSite(context.Background(), site)
	tests := []struct {
		name    string
		r       service.SiteRepository
		alias   model.ShortURL
		want    model.Site
		wantErr bool
	}{
		{
			name:    "Get stored site",
			r:       repo,
			alias:   "123",
			want:    site,
			wantErr: false,
		},
		{
			name:    "Error getting unstored site",
			r:       repo,
			alias:   "456",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := service.NewShortner(tt.r, nil)
			got, gotErr := s.Get(context.Background(), tt.alias, uuid.MustParse("f2a2f7ef-bfd5-44be-ba21-fc91af79733e"))
			if gotErr != nil {
				if !tt.wantErr {
					t.Errorf("Get() failed: %v", gotErr)
				}
				return
			}
			if tt.wantErr {
				t.Fatal("Get() succeeded unexpectedly")
			}
			if got != tt.want {
				t.Errorf("Get() = %v, want %v", got, tt.want)
			}
		})
	}
}
