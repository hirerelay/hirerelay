// SPDX-License-Identifier: Apache-2.0

// Package httpjson gets a JSON document with one GET request and tells a missing document and an unexpected status
// with the error types of package sources.
package httpjson

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/hirerelay/hirerelay/sources"
)

// Get decodes the 200 response for address into target. A 404 status gives sources.ErrNotFound, and another status
// gives a *sources.StatusError.
func Get(ctx context.Context, client *http.Client, address, userAgent string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}

	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", userAgent)

	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return sources.ErrNotFound
	default:
		return sources.StatusErrorFrom(response)
	}

	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		return fmt.Errorf("read the response: %w", err)
	}

	return nil
}
