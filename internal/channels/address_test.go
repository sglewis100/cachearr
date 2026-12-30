package channels

import (
	"testing"

	"cachearr/internal/adapter"
)

// A saved Authorization header must not follow a webhook to a new address.
func TestWebhookAddressDecidesWhereSecretsGo(t *testing.T) {
	r := adapter.NewRegistry()
	Register(r)
	for _, d := range r.List() {
		if d.Type != "webhook" {
			continue
		}
		for _, f := range d.Fields {
			if f.Key == "webhook" && f.Address {
				return
			}
		}
	}
	t.Error("the webhook's address isn't marked as one")
}
