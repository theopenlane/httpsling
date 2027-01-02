package httpsling

import (
	"bytes"
	"context"
	"fmt"
	"io"
	sdklog "log"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDump(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(HeaderContentType, ContentTypeJSON)

		if _, err := w.Write([]byte(`{"color":"red"}`)); err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
	}))

	defer ts.Close()

	b := &bytes.Buffer{}

	resp, err := Receive(Get(ts.URL), Dump(b))
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}

	defer resp.Body.Close()

	t.Log(b)

	assert.Contains(t, b.String(), "GET / HTTP/1.1")
	assert.Contains(t, b.String(), "HTTP/1.1 200 OK")
	assert.Contains(t, b.String(), `{"color":"red"}`)
}

func TestDumpToLog(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(HeaderContentType, ContentTypeJSON)

		if _, err := w.Write([]byte(`{"color":"red"}`)); err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
	}))

	defer ts.Close()

	var args []any

	resp, err := Receive(Get(ts.URL), DumpToLog(func(a ...any) {
		args = append(args, a...)
	}))
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}

	defer resp.Body.Close()

	assert.Len(t, args, 2)

	reqLog := args[0].(string)
	respLog := args[1].(string)

	assert.Contains(t, reqLog, "GET / HTTP/1.1")
	assert.Contains(t, respLog, "HTTP/1.1 200 OK")
	assert.Contains(t, respLog, `{"color":"red"}`)
}

func TestDumpToStdout(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(HeaderContentType, ContentTypeJSON)

		if _, err := w.Write([]byte(`{"color":"red"}`)); err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
	}))

	defer ts.Close()

	old := os.Stdout // keep backup of the real stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	defer func() { os.Stdout = old }()

	outC := make(chan string)
	// copy the output in a separate goroutine so printing can't block indefinitely
	go func() {
		var buf bytes.Buffer

		if _, err := io.Copy(&buf, r); err != nil {
			t.Errorf("Unexpected error: %v", err)
		}

		outC <- buf.String()
	}()

	resp, err := Receive(Get(ts.URL), DumpToStdout())
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}

	defer resp.Body.Close()

	// back to normal state
	os.Stdout = old // restoring the real stdout

	w.Close()

	out := <-outC

	assert.Contains(t, out, "GET / HTTP/1.1")
	assert.Contains(t, out, "HTTP/1.1 200 OK")
	assert.Contains(t, out, `{"color":"red"}`)
}

func TestDumpToStderr(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(HeaderContentType, ContentTypeJSON)

		if _, err := w.Write([]byte(`{"color":"red"}`)); err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
	}))

	defer ts.Close()

	old := os.Stderr // keep backup of the real stdout
	r, w, _ := os.Pipe()
	os.Stderr = w

	defer func() { os.Stderr = old }()

	outC := make(chan string)
	// copy the output in a separate goroutine so printing can't block indefinitely
	go func() {
		var buf bytes.Buffer

		if _, err := io.Copy(&buf, r); err != nil {
			t.Errorf("Unexpected error: %v", err)
		}

		outC <- buf.String()
	}()

	resp, err := Receive(Get(ts.URL), DumpToStderr())
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}

	defer resp.Body.Close()

	// back to normal state
	os.Stderr = old // restoring the real stdout

	w.Close()

	out := <-outC

	assert.Contains(t, out, "GET / HTTP/1.1")
	assert.Contains(t, out, "HTTP/1.1 200 OK")
	assert.Contains(t, out, `{"color":"red"}`)
}

func TestExpectCode(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(407)

		if _, err := w.Write([]byte("boom!")); err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
	}))

	defer ts.Close()

	r, err := New(Get(ts.URL))
	require.NoError(t, err)

	// without middleware
	var out string

	resp, err := r.Receive(&out)
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, 407, resp.StatusCode)
	require.Equal(t, "boom!", out)

	// add expect option
	r, err = r.With(ExpectCode(203))
	require.NoError(t, err)

	resp, err = r.Receive(out)

	// but an error should be returned too
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expected: 203")
	assert.Contains(t, err.Error(), "received: 407")

	defer resp.Body.Close()

	// body and response should still be returned
	assert.Equal(t, 407, resp.StatusCode)
	assert.Equal(t, "boom!", out)

	// Using the option twice: latest option should win
	resp, err = r.Receive(ExpectCode(407))
	require.NoError(t, err)

	defer resp.Body.Close()

	// original requester's expect option should be unmodified
	resp, err = r.Receive(nil)
	// but an error should be returned too
	require.Error(t, err)

	defer resp.Body.Close()
}

func TestExpectSuccessCode(t *testing.T) {
	codeToReturn := 407
	bodyToReturn := "boom!"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(codeToReturn)
		w.Write([]byte(bodyToReturn)) // nolint: errcheck
	}))

	defer ts.Close()

	// without middleware
	var out string
	resp, err := Receive(&out, Get(ts.URL))
	require.NoError(t, err)
	require.Equal(t, 407, resp.StatusCode)
	require.Equal(t, "boom!", out)

	defer resp.Body.Close()

	resp, err = Receive(out, Get(ts.URL), ExpectSuccessCode())
	// body and response should still be returned
	assert.Equal(t, 407, resp.StatusCode)
	assert.Equal(t, "boom!", out)
	// but an error should be returned too
	require.Error(t, err)
	assert.Contains(t, err.Error(), "code: 407")

	defer resp.Body.Close()

	// test positive path: if success code is returned, then no error should be returned
	successCodes := []int{200, 201, 204, 278}
	for _, code := range successCodes {
		codeToReturn = code
		resp, err := Receive(Get(ts.URL), ExpectSuccessCode())
		require.NoError(t, err, "should not have received an error for code %v", code)

		defer resp.Body.Close()
	}
}

func ExampleMiddleware() {
	var m Middleware = func(next Doer) Doer {
		return DoerFunc(func(req *http.Request) (*http.Response, error) {
			d, _ := httputil.DumpRequest(req, true)
			fmt.Println(string(d))
			return next.Do(req)
		})
	}

	resp, err := Send(m)
	if err != nil {
		fmt.Println(err)
	}

	defer resp.Body.Close()

	resp, err = Send(Use(m))
	if err != nil {
		fmt.Println(err)
	}

	defer resp.Body.Close()

	_ = Requester{
		Middleware: []Middleware{m},
	}
}

func ExampleDumpToLog() {
	resp, err := Send(DumpToLog(func(a ...any) {
		fmt.Println(a...)
	}))
	if err != nil {
		fmt.Println(err)
	}

	defer resp.Body.Close()

	resp, err = Send(DumpToLog(sdklog.Println))
	if err != nil {
		fmt.Println(err)
	}

	defer resp.Body.Close()

	// Example with a custom logger function; do not use t.Log in examples as t may be nil.
	resp, err = Send(DumpToLog(func(a ...any) {
		fmt.Println(a...)
	}))
	if err != nil {
		fmt.Println(err)
	}

	defer resp.Body.Close()
}

func ExampleExpectSuccessCode() {
	resp, err := Receive(
		MockDoer(400),
		ExpectSuccessCode(),
	)

	fmt.Println(err.Error())

	defer resp.Body.Close()
}

func ExampleExpectCode() {
	resp, err := Receive(
		MockDoer(400),
		ExpectCode(201),
	)

	fmt.Println(err.Error())

	defer resp.Body.Close()
}

type callRecorder struct {
	calls []string
}

func (c *callRecorder) middleware(name string) Middleware {
	return func(next Doer) Doer {
		return DoerFunc(func(req *http.Request) (*http.Response, error) {
			c.calls = append(c.calls, name)

			return next.Do(req)
		})
	}
}

func okRoundTripper(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: req}, nil
}

func clientIPHeader(_ *http.Request) string {
	return "10.0.0.1"
}

func emptyHeader(_ *http.Request) string {
	return ""
}

func TestTransport(t *testing.T) {
	rec := &callRecorder{}
	rt := Transport(RoundTripperFunc(okRoundTripper), rec.middleware("first"), rec.middleware("second"), rec.middleware("third"))

	req := httptest.NewRequest(http.MethodGet, "http://api.example.com/query", nil)
	resp, err := rt.RoundTrip(req)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, []string{"first", "second", "third"}, rec.calls)
}

func TestTransportNilBase(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(r.Header.Get("X-Test"))) // nolint: errcheck
	}))

	defer ts.Close()

	client := &http.Client{Transport: Transport(nil, HeaderOptions(Header("X-Test", "value")))}

	resp, err := client.Get(ts.URL)
	require.NoError(t, err)

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "value", string(body))
}

func TestClientMiddleware(t *testing.T) {
	rec := &callRecorder{}
	client := &http.Client{Transport: RoundTripperFunc(okRoundTripper)}

	require.NoError(t, ClientMiddleware(rec.middleware("first"), rec.middleware("second")).Apply(client))

	resp, err := client.Get("http://api.example.com/query")
	require.NoError(t, err)

	defer resp.Body.Close()

	assert.Equal(t, []string{"first", "second"}, rec.calls)
}

func TestForHost(t *testing.T) {
	tests := []struct {
		name   string
		url    string
		called bool
	}{
		{name: "matching host", url: "http://api.example.com/query", called: true},
		{name: "other host", url: "http://storage.example.com/file", called: false},
		{name: "host with port", url: "http://api.example.com:8080/query", called: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := &callRecorder{}
			rt := Transport(RoundTripperFunc(okRoundTripper), ForHost("api.example.com", rec.middleware("scoped")))

			req := httptest.NewRequest(http.MethodGet, tc.url, nil)
			resp, err := rt.RoundTrip(req)
			require.NoError(t, err)
			assert.Equal(t, http.StatusOK, resp.StatusCode)
			assert.Equal(t, tc.called, len(rec.calls) == 1)
		})
	}
}

func TestHeaderMiddlewareClonesRequest(t *testing.T) {
	var seen *http.Request

	rt := Transport(RoundTripperFunc(func(req *http.Request) (*http.Response, error) {
		seen = req

		return okRoundTripper(req)
	}), HeaderOptions(Header("X-Request-Id", "abc"), BearerAuth("tok"), AddHeader("X-Multi", "a"), AddHeader("X-Multi", "b")), SetHeaderFunc("X-Client-Ip", clientIPHeader))

	req := httptest.NewRequest(http.MethodGet, "http://api.example.com/query", nil)
	req.Header.Set("X-Client", "keep")

	_, err := rt.RoundTrip(req)
	require.NoError(t, err)

	assert.NotSame(t, req, seen)
	assert.Equal(t, "abc", seen.Header.Get("X-Request-Id"))
	assert.Equal(t, "Bearer tok", seen.Header.Get(HeaderAuthorization))
	assert.Equal(t, []string{"a", "b"}, seen.Header.Values("X-Multi"))
	assert.Equal(t, "10.0.0.1", seen.Header.Get("X-Client-Ip"))
	assert.Equal(t, "keep", seen.Header.Get("X-Client"))
	assert.Empty(t, req.Header.Get("X-Request-Id"))
	assert.Empty(t, req.Header.Get(HeaderAuthorization))
	assert.Empty(t, req.Header.Get("X-Client-Ip"))
}

func TestSetHeaderFuncSkipsEmpty(t *testing.T) {
	var seen *http.Request

	rt := Transport(RoundTripperFunc(func(req *http.Request) (*http.Response, error) {
		seen = req

		return okRoundTripper(req)
	}), SetHeaderFunc("X-Client-Ip", emptyHeader))

	req := httptest.NewRequest(http.MethodGet, "http://api.example.com/query", nil)

	_, err := rt.RoundTrip(req)
	require.NoError(t, err)
	assert.Same(t, req, seen)
	assert.Empty(t, seen.Header.Get("X-Client-Ip"))
}

func TestMaxResponseBytes(t *testing.T) {
	tests := []struct {
		name   string
		size   int
		tooBig bool
	}{
		{name: "under limit", size: 5},
		{name: "at limit", size: 10},
		{name: "one past limit", size: 11, tooBig: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			payload := strings.Repeat("a", tc.size)

			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Write([]byte(payload)) // nolint: errcheck
			}))

			defer ts.Close()

			var out string

			resp, err := Receive(&out, Get(ts.URL), MaxResponseBytes(10))
			if tc.tooBig {
				require.ErrorIs(t, err, ErrResponseTooLarge)
			} else {
				require.NoError(t, err)
				assert.Equal(t, payload, out)
			}

			defer resp.Body.Close()

			buf := &bytes.Buffer{}

			resp, n, err := MustNew(Get(ts.URL), MaxResponseBytes(10)).ReceiveTo(context.Background(), buf)
			if tc.tooBig {
				require.ErrorIs(t, err, ErrResponseTooLarge)
				assert.Equal(t, int64(10), n)
			} else {
				require.NoError(t, err)
				assert.Equal(t, int64(tc.size), n)
			}

			assert.Equal(t, http.StatusOK, resp.StatusCode)

			client := &http.Client{Transport: Transport(nil, MaxResponseBytes(10))}

			resp, err = client.Get(ts.URL)
			require.NoError(t, err)

			defer resp.Body.Close()

			body, err := io.ReadAll(resp.Body)
			if tc.tooBig {
				require.ErrorIs(t, err, ErrResponseTooLarge)
				assert.Len(t, body, 10)
			} else {
				require.NoError(t, err)
				assert.Equal(t, payload, string(body))
			}
		})
	}
}
