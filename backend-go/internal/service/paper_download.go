package service

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	arxivLandingPath = regexp.MustCompile(`^/(?:abs|pdf|html)/([0-9]{4}\.[0-9]{4,5}(?:v[0-9]+)?)(?:\.pdf)?/?$`)
	arxivPDFPath     = regexp.MustCompile(`^/pdf/[0-9]{4}\.[0-9]{4,5}(?:v[0-9]+)?(?:\.pdf)?$`)
	arxivDOI         = regexp.MustCompile(`(?i)^(?:(?:https://doi\.org/)?10\.48550/)?arxiv\.([0-9]{4}\.[0-9]{4,5}(?:v[0-9]+)?)$`)
	openReviewID     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	aclLandingPath   = regexp.MustCompile(`^/[A-Za-z0-9._-]+/?$`)
	aclPDFPath       = regexp.MustCompile(`^/[A-Za-z0-9._-]+\.pdf$`)
	cvfPDFPath       = regexp.MustCompile(`^/content(?:_[A-Za-z0-9]+)?/[A-Za-z0-9_-]+/papers/[A-Za-z0-9_.-]+\.pdf$`)
)

// Auto-download is limited to named publisher endpoints. Landing links outside this
// policy can still be opened manually; they are never fetched by the backend.
func approvedPaperHost(host string) bool {
	switch strings.ToLower(host) {
	case "arxiv.org", "www.arxiv.org", "openreview.net", "aclanthology.org", "openaccess.thecvf.com":
		return true
	default:
		return false
	}
}

func approvedPaperOrigin(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && u.Opaque == "" &&
		(u.Port() == "" || u.Port() == "443") && approvedPaperHost(u.Hostname())
}

func approvedPaperPDF(u *url.URL) bool {
	if !approvedPaperOrigin(u) || u.EscapedPath() != u.Path {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "arxiv.org", "www.arxiv.org":
		return u.RawQuery == "" && arxivPDFPath.MatchString(u.Path)
	case "openreview.net":
		q, err := url.ParseQuery(u.RawQuery)
		return err == nil && u.Path == "/pdf" && len(q) == 1 && len(q["id"]) == 1 && openReviewID.MatchString(q.Get("id"))
	case "aclanthology.org":
		return u.RawQuery == "" && aclPDFPath.MatchString(u.Path)
	case "openaccess.thecvf.com":
		return u.RawQuery == "" && cvfPDFPath.MatchString(u.Path)
	}
	return false
}

// ResolveDirectPDFURLs infers an automatic download only for approved sources.
func ResolveDirectPDFURLs(externalURL, doi string) []string {
	var candidates []string
	add := func(raw string) {
		candidate, err := url.Parse(raw)
		if err != nil || !approvedPaperPDF(candidate) {
			return
		}
		candidate.Fragment = ""
		raw = candidate.String()
		for _, previous := range candidates {
			if previous == raw {
				return
			}
		}
		candidates = append(candidates, raw)
	}
	if u, err := url.Parse(strings.TrimSpace(externalURL)); err == nil && approvedPaperOrigin(u) {
		switch strings.ToLower(u.Hostname()) {
		case "arxiv.org", "www.arxiv.org":
			if m := arxivLandingPath.FindStringSubmatch(u.EscapedPath()); len(m) == 2 {
				add("https://arxiv.org/pdf/" + m[1] + ".pdf")
			}
		case "openreview.net":
			if id := u.Query().Get("id"); u.Path == "/forum" && openReviewID.MatchString(id) {
				add("https://openreview.net/pdf?id=" + id)
			}
		case "aclanthology.org":
			path := strings.TrimSuffix(u.EscapedPath(), "/")
			if aclLandingPath.MatchString(path) && !strings.HasSuffix(path, ".pdf") {
				add("https://aclanthology.org" + path + ".pdf")
			}
		}
		add(u.String())
	}
	if m := arxivDOI.FindStringSubmatch(strings.TrimSpace(doi)); len(m) == 2 {
		add("https://arxiv.org/pdf/" + m[1] + ".pdf")
	}
	return candidates
}

var (
	nonPublicV4 = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
	}
	publicV6Range = netip.MustParsePrefix("2000::/3")
	nonPublicV6   = []netip.Prefix{
		netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
	}
	errPaperDestination = errors.New("PDF source not approved for automatic download")
)

func publicPaperIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	denied := nonPublicV4
	if ip.Is6() {
		if !publicV6Range.Contains(ip) {
			return false
		}
		denied = nonPublicV6
	}
	for _, prefix := range denied {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

type lookupPaperIPs func(context.Context, string, string) ([]netip.Addr, error)
type dialPaperIP func(context.Context, string, string) (net.Conn, error)

func validatedPaperDial(lookup lookupPaperIPs, dial dialPaperIP) dialPaperIP {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != "443" || !approvedPaperHost(host) {
			return nil, errPaperDestination
		}
		ips, err := lookup(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errPaperDestination
		}
		for _, ip := range ips {
			if !publicPaperIP(ip) {
				return nil, errPaperDestination
			}
		}
		// Dial the same validated address, with no second DNS lookup. net/http
		// still verifies TLS using the approved origin hostname.
		for _, ip := range ips {
			var conn net.Conn
			conn, err = dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, err
	}
}

func paperRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 4 || !approvedPaperPDF(req.URL) {
		return errPaperDestination
	}
	return nil
}

func tryDownloadOpenAccessPDF(ctx context.Context, pdfURLs []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	transport := &http.Transport{
		// Do not trust an environment proxy to connect on our behalf.
		DialContext:            validatedPaperDial(net.DefaultResolver.LookupNetIP, dialer.DialContext),
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  7 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: paperRedirect, Timeout: 12 * time.Second}
	return downloadApprovedPaperPDF(ctx, client, pdfURLs)
}

func downloadApprovedPaperPDF(ctx context.Context, client *http.Client, pdfURLs []string) ([]byte, error) {
	for _, raw := range pdfURLs {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil || !approvedPaperPDF(req.URL) {
			continue
		}
		req.Header.Set("User-Agent", "ResearchAI-AcademicFetcher/1.0")
		req.Header.Set("Accept", "application/pdf")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 || resp.ContentLength > MaxPaperUploadBytes {
			_ = resp.Body.Close()
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, MaxPaperUploadBytes+1))
		_ = resp.Body.Close()
		if readErr == nil && int64(len(data)) <= MaxPaperUploadBytes && len(data) >= 8 && string(data[:5]) == "%PDF-" {
			return data, nil
		}
	}
	return nil, errors.New("open-access PDF unavailable; open the source and upload the file manually")
}
