package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeviceFlow(t *testing.T) {
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login/device/code" {
			io.WriteString(w, `{"device_code":"d","user_code":"AB-12","verification_uri":"https://github.com/login/device","interval":5}`)
			return
		}
		if polls++; polls == 1 {
			io.WriteString(w, `{"error":"authorization_pending"}`)
			return
		}
		io.WriteString(w, `{"access_token":"a","refresh_token":"r"}`)
	}))
	defer srv.Close()
	old := webBase
	webBase = srv.URL
	defer func() { webBase = old }()

	d, err := startDevice(context.Background(), "id")
	if err != nil || d.UserCode != "AB-12" {
		t.Fatal(d, err)
	}
	got, err := waitDevice(context.Background(), "id", d, time.Millisecond)
	if err != nil || got.Access != "a" || got.Refresh != "r" || polls != 2 {
		t.Fatal(got, err, polls)
	}
}
