package service

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestResolveApprovedPaperDownloads(t *testing.T) {
	for _, tc := range []struct {
		landing, doi string
		want         []string
	}{
		{"https://arxiv.org/abs/1706.03762", "", []string{"https://arxiv.org/pdf/1706.03762.pdf"}},
		{"", "10.48550/arXiv.1706.03762", []string{"https://arxiv.org/pdf/1706.03762.pdf"}},
		{"https://openreview.net/forum?id=Paper_42", "", []string{"https://openreview.net/pdf?id=Paper_42"}},
		{"https://aclanthology.org/2024.acl-long.1/", "", []string{"https://aclanthology.org/2024.acl-long.1.pdf"}},
		{"https://openaccess.thecvf.com/content/CVPR2024/papers/Sample_Paper_CVPR_2024_paper.pdf", "", []string{"https://openaccess.thecvf.com/content/CVPR2024/papers/Sample_Paper_CVPR_2024_paper.pdf"}},
		{"https://publisher.example/paper.pdf", "", nil},
		{"http://arxiv.org/pdf/1706.03762.pdf", "", nil},
		{"https://arxiv.org:8443/pdf/1706.03762.pdf", "", nil},
	} {
		if got := ResolveDirectPDFURLs(tc.landing, tc.doi); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("resolve(%q,%q)=%v; want %v", tc.landing, tc.doi, got, tc.want)
		}
	}
	const manual = "https://publisher.example/paper.pdf"
	if got := ResolveLandingSourceURL("Paper", manual, ""); got != manual {
		t.Fatalf("manual source removed: %q", got)
	}
}

func TestPaperDownloadDialUsesOnlyValidatedPublicAddresses(t *testing.T) {
	for _, tc := range []struct {
		name string
		ips  []netip.Addr
		want string
	}{
		{"public", []netip.Addr{netip.MustParseAddr("8.8.8.8")}, "8.8.8.8:443"},
		{"public IPv6", []netip.Addr{netip.MustParseAddr("2606:4700::1111")}, "[2606:4700::1111]:443"},
		{"non-public", []netip.Addr{netip.MustParseAddr("192.0.2.10")}, ""},
		{"mixed DNS", []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("192.0.2.10")}, ""},
		{"empty DNS", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dialed string
			stubErr := errors.New("test stops before dialing")
			connect := validatedPaperDial(
				func(_ context.Context, network, host string) ([]netip.Addr, error) {
					if network != "ip" || host != "arxiv.org" {
						t.Fatalf("unexpected DNS lookup: %s %s", network, host)
					}
					return tc.ips, nil
				},
				func(_ context.Context, _, address string) (net.Conn, error) {
					dialed = address
					return nil, stubErr
				})
			_, err := connect(context.Background(), "tcp", "arxiv.org:443")
			if dialed != tc.want {
				t.Fatalf("dialed=%q; want %q", dialed, tc.want)
			}
			expected := errPaperDestination
			if tc.want != "" {
				expected = stubErr
			}
			if !errors.Is(err, expected) {
				t.Fatalf("got %v; want %v", err, expected)
			}
		})
	}
}

type paperTestRoundTripper func(*http.Request) (*http.Response, error)

func (f paperTestRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPaperDownloadRevalidatesRedirectBeforeEveryRequest(t *testing.T) {
	const start = "https://arxiv.org/pdf/1706.03762.pdf"
	const next = "https://arxiv.org/pdf/1706.03762"
	for _, tc := range []struct {
		name, location string
		wantDownload   bool
	}{
		{"approved redirect", next, true},
		{"out of scope redirect", "https://publisher.example/paper.pdf", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen []string
			client := &http.Client{CheckRedirect: paperRedirect, Transport: paperTestRoundTripper(func(r *http.Request) (*http.Response, error) {
				seen = append(seen, r.URL.String())
				if r.URL.String() == start {
					return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": []string{tc.location}}, Body: http.NoBody, Request: r}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("%PDF-1.4\nfixture")), Request: r}, nil
			})}
			data, err := downloadApprovedPaperPDF(context.Background(), client, []string{start})
			if tc.wantDownload && (err != nil || !strings.HasPrefix(string(data), "%PDF-") || !reflect.DeepEqual(seen, []string{start, next})) {
				t.Fatalf("approved PDF was not fetched: paths=%v err=%v", seen, err)
			}
			if !tc.wantDownload && (err == nil || !reflect.DeepEqual(seen, []string{start})) {
				t.Fatalf("out-of-scope redirect was not blocked: paths=%v err=%v", seen, err)
			}
		})
	}
	u, err := url.Parse(next)
	if err != nil {
		t.Fatal(err)
	}
	if err := paperRedirect(&http.Request{URL: u}, make([]*http.Request, 4)); err == nil {
		t.Fatal("redirect cap not enforced")
	}
}
