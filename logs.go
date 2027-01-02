package main

import (
	"errors"
	"io"
	"net/url"
	"strings"
)

// shortVINs passes log lines on with each VIN cut to its last four
// characters. Errors from the database and from Tesla's API name a car by its
// whole VIN, so hiding it where a line is written would miss those.
type shortVINs struct {
	out io.Writer
	cut *strings.Replacer
}

func hideVINs(out io.Writer, vins []string) io.Writer {
	var pairs []string
	for _, vin := range vins {
		if len(vin) > len(tail(vin)) {
			pairs = append(pairs, vin, "…"+tail(vin))
		}
	}
	return shortVINs{out, strings.NewReplacer(pairs...)}
}

func (s shortVINs) Write(line []byte) (int, error) {
	if _, err := s.cut.WriteString(s.out, string(line)); err != nil {
		return 0, err
	}
	return len(line), nil
}

// withoutAddress is why a request failed, without the address asked, which
// net/http puts in front: a webhook's address is a secret, and a route's
// holds positions.
func withoutAddress(err error) error {
	var failed *url.Error
	if errors.As(err, &failed) {
		return failed.Err
	}
	return err
}

// server is the scheme and host of an address, the part that can be logged.
func server(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return "an invalid address"
	}
	return u.Scheme + "://" + u.Host
}
