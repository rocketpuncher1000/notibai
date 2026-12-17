package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"strings"
)

// reachError turns a failed request to GitHub into something a person can act on. Go's own text
// ("Post "https://api.github.com/graphql": dial tcp ...") names the request, not the problem.
// All of these mean the request never got an answer, so the cause is the connection between this
// computer and GitHub, not NotiBai's code and not GitHub rejecting the sign-in.
func reachError(err error) error {
	const retry = " NotiBai tries again every minute."
	var dns *net.DNSError
	var op *net.OpError
	var netErr net.Error
	var unknownCA x509.UnknownAuthorityError
	var badCert x509.CertificateInvalidError
	var badHost x509.HostnameError
	var verify *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.Canceled):
		return errors.New("The sync was interrupted.")
	case errors.As(err, &unknownCA), errors.As(err, &badCert), errors.As(err, &badHost), errors.As(err, &verify):
		return errors.New("Could not make a secure connection to GitHub. A proxy, antivirus program or a wrong date and time on this computer can cause this.")
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return errors.New("GitHub took too long to answer. Your connection may be slow or blocked." + retry)
	case errors.As(err, &dns):
		return errors.New("Could not find GitHub on the network. Check your internet connection, VPN or DNS." + retry)
	case errors.As(err, &op):
		return errors.New("Could not connect to GitHub. Check your internet connection, VPN, proxy or firewall." + retry)
	}
	// Anything else: keep the reason, but drop the request URL that Go puts in front of it.
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	detail := strings.TrimSpace(err.Error())
	return errors.New("Could not reach GitHub. Check your internet connection." + retry + " (" + detail + ")")
}
