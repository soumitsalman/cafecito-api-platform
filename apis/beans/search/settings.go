package search

import "time"

const (
	USER_AGENT      = "testers (+https://github.com/soumitsalman/beans-search)" // "github.com/soumitsalman/cafecito-api-platform/apis"
	RETRY_COUNT     = 3
	RETRY_DELAY     = 10 * time.Second
	SEARCH_TIMEOUT  = 1 * time.Minute
	JOURNAL_TIMEOUT = 5 * time.Minute
)
