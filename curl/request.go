package curl

import (
	"io"
	"log"
	"fmt"
	"time"
	"mime"
	"bytes"
	"strings"
	"context"
	"net/url"
	"net/http"
	"net/http/httputil"
	"encoding/json/v2"
)

const (
	CONTENT_TYPE	= "Content-Type"
	TYPE_JSON		= "application/json"
	TYPE_FORM		= "application/x-www-form-urlencoded"
	//TYPE_FORM_DATA	= "multipart/form-data"
	IDEMPOTENCY_KEY = "Idempotency-Key"
)

type (
	Client struct {
		endpoint	string
		http_client	*http.Client
		options		[]Option
		verbose		bool
	}
	
	Option func(*http.Request)
)

func Option_method(method string) Option {
	return func(req *http.Request){
		req.Method = method
	}
}

func Option_header(key, value string) Option {
	return func(req *http.Request){
		req.Header.Set(key, value)
	}
}

func Option_basic_auth(auth string) Option {
	user, pass, _ := strings.Cut(auth, ":")
	return func(req *http.Request){
		req.SetBasicAuth(user, pass)
	}
}

func Option_bearer_auth(auth string) Option {
	return func(req *http.Request){
		req.Header.Set("Authorization", "Bearer "+auth)
	}
}

func Option_idempotency(key string) Option {
	return Option_header(IDEMPOTENCY_KEY, key)
}

func Option_cookie(key, value string) Option {
	return func(req *http.Request){
		req.AddCookie(&http.Cookie{
			Name:	key,
			Value:	value,
		})
	}
}

func NewClient(endpoint string, timeout int, opts ...Option) *Client {
	return &Client{
		endpoint:	strings.TrimRight(endpoint, "/"),
		http_client: &http.Client{
			Timeout: time.Duration(timeout) * time.Second,
		},
		options:	opts,
	}
}

func (c *Client) Verbose(){
	c.verbose = true
}

func (c *Client) Send(ctx context.Context, uri string, in, out any, opts ...Option) (int, http.Header, error){
	_, res, err := c.Send_raw(ctx, uri, in, opts...)
	if err != nil {
		return 0, nil, err
	}
	return response(res, out)
}

func (c *Client) Send_raw(ctx context.Context, uri string, in any, opts ...Option) (*http.Request, *http.Response, error){
	req, err := c.request(ctx, uri, in, opts...)
	if err != nil {
		return nil, nil, err
	}
	res, err := c.do(req)
	if err != nil {
		return nil, nil, err
	}
	return req, res, nil
}

func (c *Client) Endpoint_URL(uri string) string {
	url := "https://"+c.endpoint
	if uri == "" {
		return url
	}
	return url+"/"+strings.TrimLeft(uri, "/")
}

func (c *Client) request(ctx context.Context, uri string, in any, opts ...Option) (*http.Request, error){
	method, content_type, body, err := payload(in)
	if err != nil {
		return nil, err
	}
	
	req, err := http.NewRequestWithContext(ctx, method, c.Endpoint_URL(uri), body)
	if err != nil {
		return nil, err
	}
	
	req.Header.Set("Accept", TYPE_JSON)
	if content_type != "" {
		req.Header.Set(CONTENT_TYPE, content_type)
	}
	
	for _, opt := range c.options {
		opt(req)
	}
	
	for _, opt := range opts {
		opt(req)
	}
	
	return req, nil
}

func (c *Client) do(req *http.Request) (*http.Response, error){
	if c.verbose {
		dump, err := httputil.DumpRequestOut(req, true)
		if err != nil {
			log.Printf("HTTP request error: %v", err)
		} else {
			log.Printf("HTTP request:\n%s", dump)
		}
	}
	
	res, err := c.http_client.Do(req)
	if err != nil {
		return nil, err
	}
	
	if c.verbose {
		dump, err := httputil.DumpResponse(res, true)
		if err != nil {
			log.Printf("HTTP response error: %v", err)
		} else {
			log.Printf("HTTP response:\n%s", dump)
		}
	}
	
	return res, nil
}

func response(res *http.Response, out any) (int, http.Header, error){
	defer func(){
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}()
	
	req			:= res.Request
	header		:= res.Header
	status		:= res.StatusCode
	
	if status == http.StatusNoContent {
		return status, header, nil
	}
	
	content_type	:= header.Get(CONTENT_TYPE)
	out_json		:= response_JSON(content_type)
	
	if status < 200 || status >= 300 {
		b, err := io.ReadAll(res.Body)
		if err != nil {
			return status, header, fmt.Errorf("HTTP %d: Unable to read response body: %w", status, err)
		}
		
		if out_json {
			if out != nil {
				json.Unmarshal(b, out)
			}
			
			var out_err any
			if err := json.Unmarshal(b, &out_err); err == nil {
				return status, header, &Error{
					req.URL.String(),
					status,
					header,
					out_err,
				}
			}
		}
		return status, header, &Error{
			req.URL.String(),
			status,
			header,
			string(b),
		}
	}
	
	if out != nil {
		if !out_json {
			return status, header, &Error{
				req.URL.String(),
				status,
				header,
				fmt.Sprintf("Expected JSON response, but got: %s", content_type),
			}
		}
		if err := json.UnmarshalRead(res.Body, out); err != nil {
			return status, header, &Error{
				req.URL.String(),
				status,
				header,
				fmt.Sprintf("JSON unmarshal error: %v", err),
			}
		}
		return status, header, nil
	}
	
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		return status, header, fmt.Errorf("HTTP %d: Unable to read response body: %w", status, err)
	}
	
	return status, header, nil
}

func payload(in any) (string, string, io.Reader, error){
	if in == nil {
		return http.MethodGet, "", nil, nil
	}
	
	if form, ok := in.(url.Values); ok {
		return http.MethodPost, TYPE_FORM, strings.NewReader(form.Encode()), nil
	}
	
	var buf bytes.Buffer
	if err := json.MarshalWrite(&buf, in); err != nil {
		return "", "", nil, err
	}
	return http.MethodPost, TYPE_JSON, &buf, nil
}

func response_JSON(content_type string) bool {
	media_type, _, err := mime.ParseMediaType(content_type)
	if err != nil {
		return false
	}
	return media_type == TYPE_JSON || strings.HasSuffix(media_type, "+json")
}