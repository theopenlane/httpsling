package httpclient

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errBlockedHop = errors.New("blocked hop")

func blockStorageHost(req *http.Request, _ []*http.Request) error {
	if req.URL.Host == "storage.example.com" {
		return errBlockedHop
	}

	return nil
}

func TestCheckRedirects(t *testing.T) {
	tests := []struct {
		name    string
		target  string
		via     int
		wantErr error
	}{
		{name: "allowed hop", target: "http://api.example.com/next", via: 1},
		{name: "count exceeded", target: "http://api.example.com/next", via: 2, wantErr: ErrMaxAttemptsExceeded},
		{name: "check rejects hop", target: "http://storage.example.com/file", via: 1, wantErr: errBlockedHop},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client, err := New(CheckRedirects(2, blockStorageHost))
			require.NoError(t, err)

			req, err := http.NewRequest(http.MethodGet, tc.target, nil)
			require.NoError(t, err)

			err = client.CheckRedirect(req, make([]*http.Request, tc.via))
			if tc.wantErr == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, tc.wantErr)
			}
		})
	}
}

func TestMaxRedirects(t *testing.T) {
	client, err := New(MaxRedirects(1))
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodGet, "http://api.example.com", nil)
	require.NoError(t, err)

	assert.NoError(t, client.CheckRedirect(req, nil))
	assert.ErrorIs(t, client.CheckRedirect(req, make([]*http.Request, 1)), ErrMaxAttemptsExceeded)
}
