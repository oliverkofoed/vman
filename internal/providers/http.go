package providers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type object = map[string]any

var Client = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

const tsAPI = "https://api.tailscale.com/api/v2"
const cfAPI = "https://api.cloudflare.com/client/v4"

type providerError struct {
	host   string
	status int
}

func (e *providerError) Error() string {
	return fmt.Sprintf("%s returned %d, check credentials and permissions", e.host, e.status)
}

func request(method, endpoint, token string, body, out any) error {
	var r io.Reader
	content := "application/json"
	if form, ok := body.(url.Values); ok {
		r = strings.NewReader(form.Encode())
		content = "application/x-www-form-urlencoded"
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, endpoint, r)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", content)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := Client.Do(req)
	if err != nil {
		return errors.New("provider unavailable")
	}
	defer res.Body.Close()
	if method == "DELETE" && res.StatusCode == 404 {
		return nil
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return &providerError{req.URL.Host, res.StatusCode}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out)
}
