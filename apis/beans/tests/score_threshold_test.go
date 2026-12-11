package gobeansack_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/router"
	"github.com/stretchr/testify/require"
)

func TestRouterScoreThresholdBounds(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := router.NewRouter(nil, nil, nil, nil)
	for _, path := range []string{"/articles/latest", "/articles/trending", "/news/latest", "/news/trending", "/news/top-headlines", "/stories", "/preview/stories"} {
		t.Run(path, func(t *testing.T) {
			for _, q := range []string{"", "technology"} {
				t.Run("q="+q, func(t *testing.T) {
					// An invalid cursor stops after query validation, before any
					// database or embedder access. Valid thresholds must reach it.
					params := url.Values{"cursor": {"not-a-valid-cursor"}, "q": {q}}
					request := func() *httptest.ResponseRecorder {
						response := httptest.NewRecorder()
						engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+"?"+params.Encode(), nil))
						return response
					}
					baseline := request()
					require.Equal(t, http.StatusBadRequest, baseline.Code)
					require.Contains(t, baseline.Body.String(), "cursor")
					for _, value := range []string{"0", "0.998", "0.999", "-0.001", "0.9991", "1", "1.1"} {
						t.Run(value, func(t *testing.T) {
							params.Set("score_threshold", value)
							response := request()
							require.Equal(t, http.StatusBadRequest, response.Code)
							switch value {
							case "0", "0.998", "0.999":
								require.JSONEq(t, baseline.Body.String(), response.Body.String())
							default:
								require.Contains(t, response.Body.String(), "ScoreThreshold")
								require.NotContains(t, response.Body.String(), "cursor")
							}
						})
					}
				})
			}
		})
	}
}
