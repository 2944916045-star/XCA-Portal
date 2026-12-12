package gallery

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrInvalid   = errors.New("invalid gallery project")
	ErrForbidden = errors.New("gallery permission required")
	ErrConflict  = errors.New("gallery state conflict")
	coverPath    = regexp.MustCompile(`^/vibe-thumbnails/[a-zA-Z0-9_-]+\.(png|jpg|jpeg|webp|avif|svg)$`)
)

type Preview struct {
	Source string `json:"source"`
	URL    string `json:"url"`
}

type Content struct {
	Name        string   `json:"name"`
	Author      string   `json:"author"`
	Category    string   `json:"category"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Preview     Preview  `json:"preview"`
	Repository  string   `json:"repository,omitempty"`
	Thumbnail   string   `json:"thumbnail,omitempty"`
	ReleaseDate string   `json:"releaseDate"`
	Version     string   `json:"version"`
	Minimum     string   `json:"minimum,omitempty"`
	Recommended string   `json:"recommended,omitempty"`
	Changelog   string   `json:"changelog,omitempty"`
}

type Submission struct {
	RequestID string  `json:"requestId"`
	Project   Content `json:"project"`
}

type Project struct {
	ID string `json:"id"`
	Content
	Status      string    `json:"status"`
	SubmittedAt time.Time `json:"submittedAt"`
	Reason      string    `json:"reason,omitempty"`
}

type Review struct {
	ProjectID string `json:"projectId"`
	Decision  string `json:"decision"`
	Reason    string `json:"reason"`
}

func validText(value string, max int) bool {
	return !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= max
}

func validLink(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && !strings.Contains(raw, "\\") && validText(raw, 2048)
}

func (c *Content) validate() error {
	c.Name = strings.TrimSpace(c.Name)
	c.Author = strings.TrimSpace(c.Author)
	c.Description = strings.TrimSpace(c.Description)
	c.Version = strings.TrimSpace(c.Version)
	if c.Name == "" || c.Author == "" || c.Description == "" || c.Version == "" ||
		!validText(c.Name, 60) || !validText(c.Author, 40) || !validText(c.Description, 300) || !validText(c.Version, 32) ||
		!validText(c.Minimum, 200) || !validText(c.Recommended, 200) || !validText(c.Changelog, 2000) {
		return ErrInvalid
	}
	switch c.Category {
	case "web", "tools", "ai", "creative":
	default:
		return ErrInvalid
	}
	switch c.Preview.Source {
	case "club", "author", "other":
	default:
		return ErrInvalid
	}
	if !validLink(c.Preview.URL) || (c.Repository != "" && !validLink(c.Repository)) ||
		(c.Thumbnail != "" && (!coverPath.MatchString(c.Thumbnail) || len(c.Thumbnail) > 200)) {
		return ErrInvalid
	}
	if _, err := time.Parse(time.DateOnly, c.ReleaseDate); err != nil || c.Tags == nil || len(c.Tags) > 30 {
		return ErrInvalid
	}
	for i, tag := range c.Tags {
		c.Tags[i] = strings.TrimSpace(tag)
		if c.Tags[i] == "" || !validText(c.Tags[i], 120) {
			return ErrInvalid
		}
	}
	return nil
}
