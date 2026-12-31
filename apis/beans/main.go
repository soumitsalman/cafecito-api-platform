// @title 			Beans Search API
// @version 		1.0
// @description Beans helps applications discover current public information, focus retrieval with supported controls, and consume structured results.
// @schemes 		https
// @contact.name 	Project Cafecito
// @contact.url  	https://cafecito.tech
// @contact.email 	support@cafecito.tech
package main

import (
	"context"
	"os"

	"github.com/joho/godotenv"
	"github.com/rs/zerolog/log"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/db"
	_ "github.com/soumitsalman/cafecito-api-platform/apis/beans/docs"
	r "github.com/soumitsalman/cafecito-api-platform/apis/beans/router"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/search"
	"github.com/soumitsalman/cafecito-api-platform/apis/shared"
	"github.com/soumitsalman/cafecito-api-platform/apis/shared/config"
	"github.com/soumitsalman/cafecito-api-platform/apis/shared/embedding"
)

const (
	DEFAULT_PORT              = "8080"
	DEFAULT_EMBEDDER_BASE_URL = "http://localhost:10000"
)

func main() {
	if err := run(); err != nil {
		log.Error().Err(err).Msg("API stopped")
		os.Exit(1)
	}
}

func run() error {
	_ = godotenv.Load()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	responseCache, cache_err := shared.NewResponseCache()
	if cache_err != nil {
		return cache_err
	}

	conn_str := config.GetEnv("BEANSDB_CONNECTION_STRING", "", true)
	beansack := db.NewPGSack(ctx, conn_str)
	defer beansack.Close()

	embedder := embedding.NewHTTPEmbedder(
		config.GetEnv("EMBEDDER_BASE_URL", DEFAULT_EMBEDDER_BASE_URL, true),
		config.GetEnv("EMBEDDER_API_KEY", "", false),
		config.GetEnv("EMBEDDER_MODEL", "", false),
	)
	defer embedder.Close()

	settings := map[string]string{
		"EXA_API_KEY":                        os.Getenv("EXA_API_KEY"),
		"JINA_API_KEY":                       os.Getenv("JINA_API_KEY"),
		"TAVILY_API_KEY":                     os.Getenv("TAVILY_API_KEY"),
		"ANALYTICS_JOURNAL_LOCAL_DIR":        os.Getenv("ANALYTICS_JOURNAL_LOCAL_DIR"),
		"INDEXING_JOURNAL_CONNECTION_STRING": os.Getenv("INDEXING_JOURNAL_CONNECTION_STRING"),
	}
	search_engine := search.NewSearchEngine(settings)
	if err := search_engine.ConfigureLimits(os.Getenv("SEARCH_MAX_IN_FLIGHT"), os.Getenv("SEARCH_BUDGET")); err != nil {
		_ = search_engine.Close()
		return err
	}

	api := r.NewRouter(beansack, embedder, config.ParseAPIKeys(os.Getenv("API_KEY")), search_engine, responseCache)

	port := config.GetEnv("PORT", DEFAULT_PORT, false)
	addr := "0.0.0.0:" + port
	log.Info().Str("module", "MAIN").Str("addr", addr).Msg("Routes Initialized. Server starting")

	if err := shared.Serve(api, addr); err != nil {
		// Forced HTTP shutdown can leave handlers running. Never race them
		// with Close. main exits on this path.
		return err
	}
	return search_engine.Close()
}
