package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: baseURL,
		apiKey:  apiKey,
		http:    &http.Client{},
	}
}

type Attachment struct {
	ID   int
	Name string
}

type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Comment struct {
	ID          int
	Content     string
	CreatedUser *User
	Created     time.Time
	Attachments []Attachment
}

// JSON structures matching the Backlog API response
type changeLogAttachmentInfo struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type changeLogEntry struct {
	Field          string                   `json:"field"`
	AttachmentInfo *changeLogAttachmentInfo  `json:"attachmentInfo"`
}

type commentJSON struct {
	ID          int              `json:"id"`
	Content     string           `json:"content"`
	CreatedUser *User            `json:"createdUser"`
	Created     time.Time        `json:"created"`
	ChangeLog   []changeLogEntry `json:"changeLog"`
}

func (c *Client) GetComments(issueKey string) ([]Comment, error) {
	u := fmt.Sprintf("%s/api/v2/issues/%s/comments?apiKey=%s&order=asc",
		c.baseURL, url.PathEscape(issueKey), url.QueryEscape(c.apiKey))

	resp, err := c.http.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error (%d): %s", resp.StatusCode, string(body))
	}

	var raw []commentJSON
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}

	comments := make([]Comment, len(raw))
	for i, r := range raw {
		comments[i] = Comment{
			ID:          r.ID,
			Content:     r.Content,
			CreatedUser: r.CreatedUser,
			Created:     r.Created,
		}
		for _, cl := range r.ChangeLog {
			if cl.Field == "attachment" && cl.AttachmentInfo != nil {
				comments[i].Attachments = append(comments[i].Attachments, Attachment{
					ID:   cl.AttachmentInfo.ID,
					Name: cl.AttachmentInfo.Name,
				})
			}
		}
	}
	return comments, nil
}

func (c *Client) DownloadCommentAttachment(issueKey string, commentID, attachmentID int) ([]byte, error) {
	u := fmt.Sprintf("%s/api/v2/issues/%s/comments/%d/attachments/%d?apiKey=%s",
		c.baseURL, url.PathEscape(issueKey), commentID, attachmentID, url.QueryEscape(c.apiKey))

	resp, err := c.http.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed (%d)", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}
