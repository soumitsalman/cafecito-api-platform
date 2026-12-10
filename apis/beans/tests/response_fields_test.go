package gobeansack_test

import (
	"encoding/json"
	"testing"

	"github.com/soumitsalman/cafecito-api-platform/apis/beans/router"
)

func TestResponseFieldNames(t *testing.T) {
	image := "https://example.com/image.jpg"
	favicon := "https://example.com/favicon.ico"
	rssfeed := "https://example.com/feed"
	source := router.SourceDocument{Favicon: &favicon, RSSFeed: &rssfeed}
	cases := []struct {
		name    string
		payload any
		fields  map[string]any
		absent  []string
	}{
		{"article populated", router.ArticleDocument{Image: &image, Source: &source}, map[string]any{"image": image}, nil},
		{"article missing", router.ArticleDocument{}, map[string]any{"image": nil, "source": nil}, nil},
		{"story populated", router.StoryDocument{Image: image}, map[string]any{"image": image}, nil},
		{"story missing", router.StoryDocument{}, nil, []string{"image"}},
		{"source populated", source, map[string]any{"favicon": favicon, "rssfeed": rssfeed}, nil},
		{"source missing", router.SourceDocument{}, nil, []string{"favicon", "rssfeed"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := json.Marshal(tc.payload)
			if err != nil {
				t.Fatal(err)
			}
			var document map[string]any
			if err := json.Unmarshal(encoded, &document); err != nil {
				t.Fatal(err)
			}
			for key, expected := range tc.fields {
				actual, exists := document[key]
				if !exists || actual != expected {
					t.Errorf("%s = %v (present %v), want %v", key, actual, exists, expected)
				}
			}
			for _, key := range append(tc.absent, "image_url", "favicon_url", "rss_feed_url") {
				if _, exists := document[key]; exists {
					t.Errorf("unexpected field %s", key)
				}
			}
			if nested, ok := document["source"].(map[string]any); ok {
				if nested["favicon"] != favicon || nested["rssfeed"] != rssfeed {
					t.Errorf("unexpected nested source: %v", nested)
				}
				for _, key := range []string{"favicon_url", "rss_feed_url"} {
					if _, exists := nested[key]; exists {
						t.Errorf("unexpected nested field %s", key)
					}
				}
			}
		})
	}
}
