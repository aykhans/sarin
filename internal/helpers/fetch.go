package helpers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"

	"go.aykhans.me/sarin/internal/types"
)

// FetchURL downloads rawURL with a GET, refusing any status but 200 OK and a body over types.RemoteFetchLimit.
// It can return the following errors:
//   - *url.Error, which names the method and the URL
func FetchURL(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode != http.StatusOK {
		return nil, &url.Error{Op: "Get", URL: rawURL, Err: errors.New(resp.Status)}
	}

	// A declared size above the limit is refused before anything is read.
	if resp.ContentLength > types.RemoteFetchLimit {
		return nil, &url.Error{Op: "Get", URL: rawURL, Err: types.ErrRemoteFileTooLarge}
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, types.RemoteFetchLimit+1))
	if err != nil {
		return nil, &url.Error{Op: "Get", URL: rawURL, Err: err}
	}
	if len(data) > types.RemoteFetchLimit {
		return nil, &url.Error{Op: "Get", URL: rawURL, Err: types.ErrRemoteFileTooLarge}
	}

	return data, nil
}
