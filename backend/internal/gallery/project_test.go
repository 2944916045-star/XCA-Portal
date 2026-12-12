package gallery

import (
	"errors"
	"strings"
	"testing"
)

func TestContentValidation(t *testing.T) {
	newContent := func() Content {
		return Content{
			Name: "  创意大厅  ", Author: "Author", Category: "creative",
			Description: "Example", Tags: []string{" Go "},
			Preview: Preview{Source: "author", URL: "https://example.test/demo"},
			Version: "1.0", ReleaseDate: "2024-02-29",
		}
	}
	c := newContent()
	if err := c.validate(); err != nil || c.Name != "创意大厅" || c.Tags[0] != "Go" {
		t.Fatalf("unexpected normalized submission: %+v, %v", c, err)
	}
	c.Name = strings.Repeat("图", 60)
	c.Thumbnail = "/vibe-thumbnails/cover-1.webp"
	c.Repository = "https://example.test/source"
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Content){
		"title too long":       func(c *Content) { c.Name = strings.Repeat("图", 61) },
		"empty author":         func(c *Content) { c.Author = "   " },
		"invalid date":         func(c *Content) { c.ReleaseDate = "2025-02-29" },
		"unknown category":     func(c *Content) { c.Category = "misc" },
		"invalid source":       func(c *Content) { c.Preview.Source = "unlisted" },
		"embedded credentials": func(c *Content) { c.Preview.URL = "https://user@example.test/" },
		"non-web repository":   func(c *Content) { c.Repository = "file:///example" },
		"external cover":       func(c *Content) { c.Thumbnail = "https://example.test/a.png" },
		"inline cover":         func(c *Content) { c.Thumbnail = "data:image/png;base64,AA==" },
		"invalid path":         func(c *Content) { c.Thumbnail = "/vibe-thumbnails/../test.png" },
		"no tags array":        func(c *Content) { c.Tags = nil },
		"empty tag":            func(c *Content) { c.Tags = []string{" "} },
		"null character":       func(c *Content) { c.Description = "test\x00" },
	} {
		t.Run(name, func(t *testing.T) {
			c := newContent()
			change(&c)
			if !errors.Is(c.validate(), ErrInvalid) {
				t.Fatal("invalid submission was accepted")
			}
		})
	}
}
