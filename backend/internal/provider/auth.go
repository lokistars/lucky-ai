package provider

import (
	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func openAICompatAuth(cfg config.Provider) (header, value string) {
	if cfg.AuthHeader == "" {
		return "Authorization", "Bearer " + cfg.APIKey
	}
	return cfg.AuthHeader, cfg.APIKey
}
