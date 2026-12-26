package ksef_test

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"

	"github.com/CodartEU/ksef-go/pkg/ksef"
)

// toServer is a transport that sends all requests to a test server.
type toServer struct{ address *url.URL }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = t.address.Scheme, t.address.Host
	return http.DefaultTransport.RoundTrip(r)
}

// To test a program without KSeF, send the requests to a server of your own.
func ExampleWithHTTPClient() {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		fmt.Println(r.Method, r.URL.Path)
	}))
	address, err := url.Parse(server.URL)
	if err != nil {
		log.Fatal(err)
	}

	client, err := ksef.NewClient(ksef.Test,
		ksef.WithHTTPClient(&http.Client{Transport: toServer{address}}))
	if err != nil {
		log.Fatal(err)
	}
	_, err = client.Do(context.Background(), ksef.Request{Method: http.MethodPost, Path: "/auth/challenge"})
	if err != nil {
		log.Fatal(err)
	}
	server.Close()
	// Output: POST /v2/auth/challenge
}
