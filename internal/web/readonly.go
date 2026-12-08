package web

import "net/http"

// Lesezugang (Rolle store.RoleReader, z. B. für die Steuerberatung): darf alle Seiten ansehen, Dokumente und
// Auswertungen herunterladen und exportieren, aber nichts ändern. Geprüft wird zentral in appWith nach dem
// Routenmuster – neue Routen sind damit für Leser automatisch gesperrt, sobald sie etwas ändern (POST).

// readerPOST: die einzigen Änderungen, die ein Leser vornehmen darf – sein eigenes Konto.
var readerPOST = map[string]bool{
	"POST /logout":               true,
	"POST /account/password":     true,
	"POST /account/totp/setup":   true,
	"POST /account/totp/enable":  true,
	"POST /account/totp/disable": true,
}

// readerDeniedGET: Seiten ohne Änderung, die trotzdem gesperrt sind – Datensicherungen enthalten Passwort-Hashes
// und Zwei-Faktor-Schlüssel aller Benutzer, die Bankanbindung ist Einrichtung.
var readerDeniedGET = map[string]bool{
	"GET /backup":              true,
	"GET /backup/files/{name}": true,
	"GET /bank/connect":        true,
}

// readerAllowed prüft eine Anfrage eines Lesers anhand des Routenmusters.
func readerAllowed(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return !readerDeniedGET[r.Pattern]
	}
	return readerPOST[r.Pattern]
}
