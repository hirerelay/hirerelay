// SPDX-License-Identifier: AGPL-3.0-only

package version_test

import (
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/version"
)

func TestUserAgent(t *testing.T) {
	t.Parallel()

	userAgent := version.UserAgent()

	product, comment, ok := strings.Cut(userAgent, " ")
	if !ok || product != "hirerelay/"+version.String() || comment != "(+https://github.com/hirerelay/hirerelay)" {
		t.Fatalf("User-Agent = %q", userAgent)
	}

	if strings.ContainsAny(product, " \t()") {
		t.Fatalf("the product token %q has characters that a User-Agent does not allow", product)
	}
}
