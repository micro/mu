package app

import "html"

// GoogleDisconnectForm is the same service-specific action in Account and the
// service's own page. The account handler validates the service and return path.
func GoogleDisconnectForm(service, label, returnTo, csrf string) string {
	return `<form method="POST" action="/oauth2/google/disconnect" class="form-action">` + CSRFField(csrf) +
		`<input type="hidden" name="service" value="` + html.EscapeString(service) + `"><input type="hidden" name="return" value="` + html.EscapeString(returnTo) + `"><button type="submit" class="btn btn-quiet" aria-label="Disconnect ` + html.EscapeString(label) + ` in Micro">Disconnect</button></form>`
}
