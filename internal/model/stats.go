package model

// StatsResponse представляет DTO-модель ответа со статистикой сервиса
// для внутреннего эндпоинта GET /api/internal/stats.
type StatsResponse struct {
	URLs  int `json:"urls"`
	Users int `json:"users"`
}
