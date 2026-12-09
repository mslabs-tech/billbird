// Package store kapselt die SQLite-Datenbank (eine Datei, kein eigener Server).
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("nicht gefunden")
	ErrNotDraft = errors.New("die Rechnung ist festgeschrieben und kann nicht mehr geändert werden")
)

// Loc ist die Zeitzone für Rechnungsdaten.
var Loc = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return time.UTC
	}
	return l
}()

func Today() string { return time.Now().In(Loc).Format("2006-01-02") }
func nowTS() string { return time.Now().UTC().Format(time.RFC3339) }

type Store struct {
	db        *sql.DB
	path      string
	timesheet TimesheetRenderer // erzeugt beim Festschreiben den Stundennachweis (nil = keiner)
}

func Open(path string) (*Store, error) {
	// _txlock=immediate: jede Transaktion sperrt sofort für Schreibzugriffe,
	// dadurch sind Rechnungsnummern lückenlos und ohne Deadlocks.
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)&_txlock=immediate", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	s := &Store{db: db, path: path}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("Migration: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }
func (s *Store) Ping() error  { return s.db.Ping() }

func (s *Store) withTx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// nextNumber zählt einen Nummernkreis innerhalb einer Transaktion hoch.
func nextNumber(tx *sql.Tx, key string) (int64, error) {
	var n int64
	err := tx.QueryRow(`INSERT INTO number_counters(key, next) VALUES(?, 2)
		ON CONFLICT(key) DO UPDATE SET next = next + 1 RETURNING next - 1`, key).Scan(&n)
	return n, err
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func (s *Store) migrate() error {
	var v int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("Version %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

var migrations = []string{`
CREATE TABLE settings (id INTEGER PRIMARY KEY CHECK (id = 1), data TEXT NOT NULL);

CREATE TABLE users (
	id INTEGER PRIMARY KEY,
	username TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash TEXT NOT NULL,
	totp_secret TEXT NOT NULL DEFAULT '',
	totp_last_step INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	csrf TEXT NOT NULL,
	mfa_ok INTEGER NOT NULL DEFAULT 0,
	flash TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);

CREATE TABLE api_tokens (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL,
	last_used_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE number_counters (key TEXT PRIMARY KEY, next INTEGER NOT NULL);

CREATE TABLE customers (
	id INTEGER PRIMARY KEY,
	number TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	contact TEXT NOT NULL DEFAULT '',
	street TEXT NOT NULL DEFAULT '',
	zip TEXT NOT NULL DEFAULT '',
	city TEXT NOT NULL DEFAULT '',
	country TEXT NOT NULL DEFAULT 'DE',
	email TEXT NOT NULL DEFAULT '',
	vat_id TEXT NOT NULL DEFAULT '',
	buyer_ref TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	external_ref TEXT UNIQUE,
	archived INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE TABLE invoices (
	id INTEGER PRIMARY KEY,
	number TEXT UNIQUE,
	kind TEXT NOT NULL DEFAULT 'invoice' CHECK (kind IN ('invoice','cancellation')),
	status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','open','paid','cancelled')),
	customer_id INTEGER REFERENCES customers(id),
	cust_number TEXT NOT NULL DEFAULT '',
	cust_name TEXT NOT NULL DEFAULT '',
	cust_contact TEXT NOT NULL DEFAULT '',
	cust_street TEXT NOT NULL DEFAULT '',
	cust_zip TEXT NOT NULL DEFAULT '',
	cust_city TEXT NOT NULL DEFAULT '',
	cust_country TEXT NOT NULL DEFAULT 'DE',
	cust_email TEXT NOT NULL DEFAULT '',
	cust_vat_id TEXT NOT NULL DEFAULT '',
	cust_buyer_ref TEXT NOT NULL DEFAULT '',
	issue_date TEXT NOT NULL DEFAULT '',
	service_from TEXT NOT NULL DEFAULT '',
	service_to TEXT NOT NULL DEFAULT '',
	due_date TEXT NOT NULL DEFAULT '',
	subject TEXT NOT NULL DEFAULT '',
	intro TEXT NOT NULL DEFAULT '',
	closing TEXT NOT NULL DEFAULT '',
	small_business INTEGER NOT NULL DEFAULT 0,
	net_cents INTEGER NOT NULL DEFAULT 0,
	tax_cents INTEGER NOT NULL DEFAULT 0,
	gross_cents INTEGER NOT NULL DEFAULT 0,
	currency TEXT NOT NULL DEFAULT 'EUR',
	cancels_id INTEGER REFERENCES invoices(id),
	source TEXT NOT NULL DEFAULT 'manual',
	external_ref TEXT UNIQUE,
	paid_at TEXT,
	seller_snapshot TEXT NOT NULL DEFAULT '',
	pdf BLOB,
	xml BLOB,
	created_at TEXT NOT NULL,
	finalized_at TEXT
);
CREATE INDEX invoices_status ON invoices(status);
CREATE INDEX invoices_customer ON invoices(customer_id);

CREATE TABLE invoice_items (
	id INTEGER PRIMARY KEY,
	invoice_id INTEGER NOT NULL REFERENCES invoices(id) ON DELETE CASCADE,
	pos INTEGER NOT NULL,
	description TEXT NOT NULL,
	quantity_milli INTEGER NOT NULL,
	unit TEXT NOT NULL DEFAULT '',
	unit_price_cents INTEGER NOT NULL,
	tax_rate_bp INTEGER NOT NULL,
	net_cents INTEGER NOT NULL
);
CREATE INDEX invoice_items_invoice ON invoice_items(invoice_id);

-- GoBD: festgeschriebene Rechnungen sind unveränderlich. Nur Zahlungsstatus
-- (status, paid_at) darf sich noch ändern; Korrektur nur per Stornorechnung.
CREATE TRIGGER invoices_immutable BEFORE UPDATE ON invoices
WHEN OLD.finalized_at IS NOT NULL AND (
	NEW.number IS NOT OLD.number OR NEW.kind IS NOT OLD.kind OR NEW.customer_id IS NOT OLD.customer_id OR
	NEW.cust_number IS NOT OLD.cust_number OR NEW.cust_name IS NOT OLD.cust_name OR NEW.cust_contact IS NOT OLD.cust_contact OR
	NEW.cust_street IS NOT OLD.cust_street OR NEW.cust_zip IS NOT OLD.cust_zip OR NEW.cust_city IS NOT OLD.cust_city OR
	NEW.cust_country IS NOT OLD.cust_country OR NEW.cust_email IS NOT OLD.cust_email OR NEW.cust_vat_id IS NOT OLD.cust_vat_id OR
	NEW.cust_buyer_ref IS NOT OLD.cust_buyer_ref OR NEW.issue_date IS NOT OLD.issue_date OR
	NEW.service_from IS NOT OLD.service_from OR NEW.service_to IS NOT OLD.service_to OR NEW.due_date IS NOT OLD.due_date OR
	NEW.subject IS NOT OLD.subject OR NEW.intro IS NOT OLD.intro OR NEW.closing IS NOT OLD.closing OR
	NEW.small_business IS NOT OLD.small_business OR NEW.net_cents IS NOT OLD.net_cents OR NEW.tax_cents IS NOT OLD.tax_cents OR
	NEW.gross_cents IS NOT OLD.gross_cents OR NEW.currency IS NOT OLD.currency OR NEW.cancels_id IS NOT OLD.cancels_id OR
	NEW.seller_snapshot IS NOT OLD.seller_snapshot OR NEW.pdf IS NOT OLD.pdf OR NEW.xml IS NOT OLD.xml OR
	NEW.finalized_at IS NOT OLD.finalized_at OR NEW.created_at IS NOT OLD.created_at)
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen sind unveränderlich'); END;

CREATE TRIGGER invoices_nodelete BEFORE DELETE ON invoices WHEN OLD.finalized_at IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen dürfen nicht gelöscht werden'); END;

CREATE TRIGGER items_immutable_ins BEFORE INSERT ON invoice_items
WHEN (SELECT finalized_at FROM invoices WHERE id = NEW.invoice_id) IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen sind unveränderlich'); END;
CREATE TRIGGER items_immutable_upd BEFORE UPDATE ON invoice_items
WHEN (SELECT finalized_at FROM invoices WHERE id = OLD.invoice_id) IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen sind unveränderlich'); END;
CREATE TRIGGER items_immutable_del BEFORE DELETE ON invoice_items
WHEN (SELECT finalized_at FROM invoices WHERE id = OLD.invoice_id) IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen sind unveränderlich'); END;

CREATE TABLE rules (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	match_counterparty TEXT NOT NULL DEFAULT '',
	match_iban TEXT NOT NULL DEFAULT '',
	match_purpose TEXT NOT NULL DEFAULT '',
	min_cents INTEGER NOT NULL DEFAULT 0,
	max_cents INTEGER NOT NULL DEFAULT 0,
	customer_id INTEGER NOT NULL REFERENCES customers(id),
	description TEXT NOT NULL,
	unit TEXT NOT NULL DEFAULT '',
	tax_rate_bp INTEGER NOT NULL DEFAULT 1900,
	auto_finalize INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE TABLE bank_transactions (
	id INTEGER PRIMARY KEY,
	dedupe_key TEXT NOT NULL UNIQUE,
	booking_date TEXT NOT NULL,
	value_date TEXT NOT NULL DEFAULT '',
	amount_cents INTEGER NOT NULL,
	currency TEXT NOT NULL DEFAULT 'EUR',
	counterparty TEXT NOT NULL DEFAULT '',
	counterparty_iban TEXT NOT NULL DEFAULT '',
	purpose TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new','matched','ignored','outgoing')),
	invoice_id INTEGER REFERENCES invoices(id),
	rule_id INTEGER REFERENCES rules(id) ON DELETE SET NULL,
	note TEXT NOT NULL DEFAULT '',
	imported_at TEXT NOT NULL
);
CREATE INDEX bank_tx_status ON bank_transactions(status);
CREATE INDEX bank_tx_invoice ON bank_transactions(invoice_id);

CREATE TABLE audit_log (
	id INTEGER PRIMARY KEY,
	ts TEXT NOT NULL,
	actor TEXT NOT NULL,
	action TEXT NOT NULL,
	entity TEXT NOT NULL DEFAULT '',
	entity_id INTEGER NOT NULL DEFAULT 0,
	detail TEXT NOT NULL DEFAULT ''
);
`, `
-- Wiederkehrende Rechnungen
CREATE TABLE recurring (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	customer_id INTEGER NOT NULL REFERENCES customers(id),
	interval_months INTEGER NOT NULL DEFAULT 1 CHECK (interval_months BETWEEN 1 AND 36),
	next_date TEXT NOT NULL,
	end_date TEXT NOT NULL DEFAULT '',
	period TEXT NOT NULL DEFAULT 'current' CHECK (period IN ('current','previous','none')),
	subject TEXT NOT NULL DEFAULT '',
	intro TEXT NOT NULL DEFAULT '',
	closing TEXT NOT NULL DEFAULT '',
	items TEXT NOT NULL DEFAULT '[]',
	auto_finalize INTEGER NOT NULL DEFAULT 1,
	auto_send INTEGER NOT NULL DEFAULT 0,
	last_run TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
ALTER TABLE invoices ADD COLUMN sent_at TEXT;
ALTER TABLE invoices ADD COLUMN recurring_id INTEGER REFERENCES recurring(id) ON DELETE SET NULL;
ALTER TABLE invoices ADD COLUMN recurring_period TEXT;
CREATE UNIQUE INDEX invoices_recurring_period ON invoices(recurring_id, recurring_period) WHERE recurring_id IS NOT NULL;

CREATE TABLE email_log (
	id INTEGER PRIMARY KEY,
	invoice_id INTEGER REFERENCES invoices(id),
	recipient TEXT NOT NULL,
	subject TEXT NOT NULL,
	sent_at TEXT NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL DEFAULT ''
);
CREATE INDEX email_log_invoice ON email_log(invoice_id);

-- Belege (Ausgaben und sonstige Einnahmen)
CREATE TABLE receipts (
	id INTEGER PRIMARY KEY,
	number TEXT NOT NULL UNIQUE,
	kind TEXT NOT NULL DEFAULT 'expense' CHECK (kind IN ('expense','income')),
	receipt_date TEXT NOT NULL,
	supplier TEXT NOT NULL DEFAULT '',
	supplier_vat_id TEXT NOT NULL DEFAULT '',
	external_no TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL,
	net_cents INTEGER NOT NULL DEFAULT 0,
	tax_cents INTEGER NOT NULL DEFAULT 0,
	gross_cents INTEGER NOT NULL DEFAULT 0,
	due_date TEXT NOT NULL DEFAULT '',
	paid_at TEXT NOT NULL DEFAULT '',
	payment_method TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'manual',
	notes TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX receipts_date ON receipts(receipt_date);
CREATE INDEX receipts_paid ON receipts(paid_at);

CREATE TABLE receipt_files (
	id INTEGER PRIMARY KEY,
	receipt_id INTEGER NOT NULL REFERENCES receipts(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	mime TEXT NOT NULL,
	size INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	data BLOB NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX receipt_files_receipt ON receipt_files(receipt_id);

ALTER TABLE bank_transactions ADD COLUMN receipt_id INTEGER REFERENCES receipts(id) ON DELETE SET NULL;
CREATE INDEX bank_tx_receipt ON bank_transactions(receipt_id);
-- Ausgänge werden jetzt ebenfalls abgeglichen (Belege)
UPDATE bank_transactions SET status = 'new' WHERE status = 'outgoing';

-- Regeln für Abbuchungen: erzeugen Ausgabenbelege (z. B. Hosting, Telefon)
CREATE TABLE expense_rules (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	match_counterparty TEXT NOT NULL DEFAULT '',
	match_iban TEXT NOT NULL DEFAULT '',
	match_purpose TEXT NOT NULL DEFAULT '',
	min_cents INTEGER NOT NULL DEFAULT 0,
	max_cents INTEGER NOT NULL DEFAULT 0,
	supplier TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL,
	tax_rate_bp INTEGER NOT NULL DEFAULT 1900,
	created_at TEXT NOT NULL
);

-- Automatischer Kontoabruf (PSD2 über Enable Banking)
CREATE TABLE bank_connections (
	id INTEGER PRIMARY KEY,
	provider TEXT NOT NULL DEFAULT 'enablebanking',
	aspsp_name TEXT NOT NULL,
	aspsp_country TEXT NOT NULL,
	state TEXT NOT NULL DEFAULT '',
	session_id TEXT NOT NULL DEFAULT '',
	account_uid TEXT NOT NULL DEFAULT '',
	iban TEXT NOT NULL DEFAULT '',
	account_name TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','active','expired','error','removed')),
	valid_until TEXT NOT NULL DEFAULT '',
	last_sync_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
`, `
-- Schlüssel gegen Doppelimporte: eine Buchung kann Schlüssel aus mehreren
-- Quellen tragen (CSV, CAMT, automatischer Abruf), jeder Schlüssel gehört zu
-- genau einer Buchung.
CREATE TABLE bank_tx_keys (
	key TEXT PRIMARY KEY,
	tx_id INTEGER NOT NULL REFERENCES bank_transactions(id) ON DELETE CASCADE,
	source TEXT NOT NULL
);
CREATE INDEX bank_tx_keys_tx ON bank_tx_keys(tx_id, source);
INSERT INTO bank_tx_keys(key, tx_id, source)
	SELECT dedupe_key, id, CASE WHEN dedupe_key LIKE 'eb:%' OR dedupe_key LIKE 'ebh:%' THEN 'api'
		WHEN dedupe_key LIKE 'camt:%' THEN 'camt' ELSE 'csv' END FROM bank_transactions;
CREATE INDEX bank_tx_amount ON bank_transactions(amount_cents, booking_date);
`, `
-- Eigene Kategorien: jede zeigt auf eine feste EÜR-Position (Positions in
-- receipts.go). Die Startkategorien tragen den Schlüssel ihrer Position, damit
-- vorhandene Belege unverändert passen.
CREATE TABLE categories (
	key TEXT PRIMARY KEY,
	label TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('income','expense')),
	position TEXT NOT NULL,
	archived INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT ''
);
INSERT INTO categories(key, label, kind, position) VALUES
	('erloese', 'Umsatzerlöse', 'income', 'erloese'),
	('einnahme_sonstige', 'Sonstige Einnahmen', 'income', 'einnahme_sonstige'),
	('ust_erstattung', 'Umsatzsteuer-Erstattung', 'income', 'ust_erstattung'),
	('fremdleistungen', 'Fremdleistungen, Subunternehmer', 'expense', 'fremdleistungen'),
	('waren', 'Waren, Material', 'expense', 'waren'),
	('software', 'Software, IT, Hosting, Cloud', 'expense', 'software'),
	('telekom', 'Telefon, Internet', 'expense', 'telekom'),
	('buero', 'Bürobedarf, Porto', 'expense', 'buero'),
	('werbung', 'Werbekosten', 'expense', 'werbung'),
	('raum', 'Raumkosten, Miete', 'expense', 'raum'),
	('miete_wg', 'Miete/Leasing für Geräte', 'expense', 'miete_wg'),
	('gwg', 'Geringwertige Wirtschaftsgüter', 'expense', 'gwg'),
	('anlage', 'Anlagegüter (Abschreibung)', 'expense', 'anlage'),
	('reise', 'Reisekosten', 'expense', 'reise'),
	('kfz', 'Kfz-Kosten', 'expense', 'kfz'),
	('bewirtung', 'Bewirtung', 'expense', 'bewirtung'),
	('fortbildung', 'Fortbildung, Fachliteratur', 'expense', 'fortbildung'),
	('beratung', 'Steuerberatung, Buchführung', 'expense', 'beratung'),
	('versicherung', 'Versicherungen, Beiträge', 'expense', 'versicherung'),
	('gebuehren', 'Kontoführung, Zahlungsgebühren', 'expense', 'gebuehren'),
	('personal', 'Personalkosten', 'expense', 'personal'),
	('sonstige', 'Sonstige Betriebsausgaben', 'expense', 'sonstige'),
	('ust_zahlung', 'Umsatzsteuer-Zahlung', 'expense', 'ust_zahlung');
-- Einordnung von Rechnungen (bewusst nicht im Trigger invoices_immutable: keine Belegangabe)
ALTER TABLE invoices ADD COLUMN category TEXT NOT NULL DEFAULT '';
UPDATE invoices SET category = 'erloese';
CREATE INDEX invoices_category ON invoices(category);
CREATE INDEX receipts_category ON receipts(category);
ALTER TABLE recurring ADD COLUMN category TEXT NOT NULL DEFAULT '';
ALTER TABLE rules ADD COLUMN category TEXT NOT NULL DEFAULT '';
`, `
-- 10-Tage-Regel (§ 11 Abs. 1 S. 2, Abs. 2 S. 2 EStG): regelmäßig wiederkehrende Zahlungen
-- kurz vor/nach dem Jahreswechsel zählen im Jahr, zu dem sie wirtschaftlich gehören.
-- Leer = Jahr des Zahlungsdatums. Bei Rechnungen bewusst nicht im Trigger
-- invoices_immutable: reine EÜR-Zuordnung, ändert weder Beleg noch PDF/XML.
ALTER TABLE receipts ADD COLUMN eur_year TEXT NOT NULL DEFAULT '';
ALTER TABLE invoices ADD COLUMN eur_year TEXT NOT NULL DEFAULT '';
`, `
-- Verfahrensdokumentation (GoBD): jede Fassung ist eine eigene, unveränderliche Version.
-- answers = Angaben des Nutzers (JSON), document = daraus erzeugter Text zum Zeitpunkt des Speicherns.
CREATE TABLE procdoc_versions (
	id INTEGER PRIMARY KEY,
	created_at TEXT NOT NULL,
	actor TEXT NOT NULL,
	valid_from TEXT NOT NULL,
	answers TEXT NOT NULL,
	document TEXT NOT NULL
);
CREATE TRIGGER procdoc_no_update BEFORE UPDATE ON procdoc_versions
BEGIN SELECT RAISE(ABORT, 'Versionen der Verfahrensdokumentation sind unveränderlich'); END;
CREATE TRIGGER procdoc_no_delete BEFORE DELETE ON procdoc_versions
BEGIN SELECT RAISE(ABORT, 'Versionen der Verfahrensdokumentation sind unveränderlich'); END;
`, `
-- Bruttopreise (Preise inkl. USt, Steuer wird je Satz herausgerechnet). Gehört zum Beleg:
-- deshalb in den Trigger invoices_immutable aufgenommen (Trigger neu angelegt).
ALTER TABLE invoices ADD COLUMN prices_gross INTEGER NOT NULL DEFAULT 0;
DROP TRIGGER invoices_immutable;
CREATE TRIGGER invoices_immutable BEFORE UPDATE ON invoices
WHEN OLD.finalized_at IS NOT NULL AND (
	NEW.number IS NOT OLD.number OR NEW.kind IS NOT OLD.kind OR NEW.customer_id IS NOT OLD.customer_id OR
	NEW.cust_number IS NOT OLD.cust_number OR NEW.cust_name IS NOT OLD.cust_name OR NEW.cust_contact IS NOT OLD.cust_contact OR
	NEW.cust_street IS NOT OLD.cust_street OR NEW.cust_zip IS NOT OLD.cust_zip OR NEW.cust_city IS NOT OLD.cust_city OR
	NEW.cust_country IS NOT OLD.cust_country OR NEW.cust_email IS NOT OLD.cust_email OR NEW.cust_vat_id IS NOT OLD.cust_vat_id OR
	NEW.cust_buyer_ref IS NOT OLD.cust_buyer_ref OR NEW.issue_date IS NOT OLD.issue_date OR
	NEW.service_from IS NOT OLD.service_from OR NEW.service_to IS NOT OLD.service_to OR NEW.due_date IS NOT OLD.due_date OR
	NEW.subject IS NOT OLD.subject OR NEW.intro IS NOT OLD.intro OR NEW.closing IS NOT OLD.closing OR
	NEW.small_business IS NOT OLD.small_business OR NEW.prices_gross IS NOT OLD.prices_gross OR NEW.net_cents IS NOT OLD.net_cents OR NEW.tax_cents IS NOT OLD.tax_cents OR
	NEW.gross_cents IS NOT OLD.gross_cents OR NEW.currency IS NOT OLD.currency OR NEW.cancels_id IS NOT OLD.cancels_id OR
	NEW.seller_snapshot IS NOT OLD.seller_snapshot OR NEW.pdf IS NOT OLD.pdf OR NEW.xml IS NOT OLD.xml OR
	NEW.finalized_at IS NOT OLD.finalized_at OR NEW.created_at IS NOT OLD.created_at)
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen sind unveränderlich'); END;
`, `
-- Stripe: jede Bewegung des Stripe-Guthabens wird genau einmal verarbeitet.
-- status: done | open (Auszahlung, Bankbuchung steht aus) | manual (bitte prüfen) | skipped
CREATE TABLE stripe_tx (
	id TEXT PRIMARY KEY,
	type TEXT NOT NULL,
	tx_date TEXT NOT NULL,
	amount_cents INTEGER NOT NULL,
	fee_cents INTEGER NOT NULL,
	currency TEXT NOT NULL,
	source_id TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL CHECK (status IN ('done','open','manual','skipped')),
	note TEXT NOT NULL DEFAULT '',
	invoice_id INTEGER REFERENCES invoices(id),
	receipt_id INTEGER REFERENCES receipts(id),
	bank_tx_id INTEGER REFERENCES bank_transactions(id),
	processed_at TEXT NOT NULL
);
CREATE INDEX stripe_tx_source ON stripe_tx(source_id);
CREATE INDEX stripe_tx_status ON stripe_tx(status);
CREATE TABLE stripe_state (id INTEGER PRIMARY KEY CHECK (id = 1), last_sync_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '');
INSERT INTO stripe_state(id) VALUES(1);
`,
	`ALTER TABLE stripe_state ADD COLUMN last_webhook_at TEXT NOT NULL DEFAULT '';
ALTER TABLE stripe_state ADD COLUMN last_webhook_type TEXT NOT NULL DEFAULT '';
`, `
-- Anlagegüter (Belege der Position „anlage“): Abschreibungsart (linear | pool = Sammelposten),
-- Nutzungsdauer in Jahren (0 = noch nicht festgelegt), Anschaffungsdatum (leer = Belegdatum), Abgangsdatum.
ALTER TABLE receipts ADD COLUMN asset_method TEXT NOT NULL DEFAULT '';
ALTER TABLE receipts ADD COLUMN asset_life_years INTEGER NOT NULL DEFAULT 0;
ALTER TABLE receipts ADD COLUMN acquired_on TEXT NOT NULL DEFAULT '';
ALTER TABLE receipts ADD COLUMN disposed_on TEXT NOT NULL DEFAULT '';
UPDATE receipts SET asset_method = 'linear' WHERE category IN (SELECT key FROM categories WHERE position = 'anlage');
`, `
-- Zahlungen zu Rechnungen (Teilzahlungen; bei Stornos Erstattungen, negativ). Netto und Steuer
-- werden beim Erfassen anteilig aufgeteilt (siehe payments.go). invoices.paid_at bleibt der Tag der
-- vollständigen Zahlung. Bisher bezahlte Rechnungen erhalten genau eine Zahlung über den ganzen Betrag.
CREATE TABLE invoice_payments (
	id INTEGER PRIMARY KEY,
	invoice_id INTEGER NOT NULL REFERENCES invoices(id),
	paid_on TEXT NOT NULL,
	amount_cents INTEGER NOT NULL,
	net_cents INTEGER NOT NULL,
	tax_cents INTEGER NOT NULL,
	bank_tx_id INTEGER REFERENCES bank_transactions(id) ON DELETE SET NULL,
	source TEXT NOT NULL DEFAULT 'manual',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	CHECK (amount_cents <> 0 AND net_cents + tax_cents = amount_cents)
);
CREATE INDEX invoice_payments_invoice ON invoice_payments(invoice_id);
CREATE INDEX invoice_payments_date ON invoice_payments(paid_on);
CREATE INDEX invoice_payments_bank ON invoice_payments(bank_tx_id);
INSERT INTO invoice_payments(invoice_id, paid_on, amount_cents, net_cents, tax_cents, bank_tx_id, source, created_at)
	SELECT i.id, substr(i.paid_at, 1, 10), i.gross_cents, i.net_cents, i.tax_cents,
		(SELECT MIN(t.id) FROM bank_transactions t WHERE t.invoice_id = i.id), 'migration', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
	FROM invoices i WHERE i.finalized_at IS NOT NULL AND i.paid_at IS NOT NULL AND i.gross_cents <> 0
		AND i.kind IN ('invoice', 'cancellation');
`, `
-- Mahnwesen: jede Zahlungserinnerung (Stufe 0) bzw. Mahnung (Stufe 1–3) ist ein eigenes, unveränderliches
-- Schreiben mit gespeichertem PDF. Nur sent_at darf sich noch ändern; löschen ist nicht möglich.
CREATE TABLE dunnings (
	id INTEGER PRIMARY KEY,
	invoice_id INTEGER NOT NULL REFERENCES invoices(id),
	level INTEGER NOT NULL CHECK (level BETWEEN 0 AND 3),
	issue_date TEXT NOT NULL,
	due_date TEXT NOT NULL,
	open_cents INTEGER NOT NULL CHECK (open_cents > 0),
	fee_cents INTEGER NOT NULL CHECK (fee_cents >= 0),
	fees_before_cents INTEGER NOT NULL CHECK (fees_before_cents >= 0),
	text TEXT NOT NULL,
	pdf BLOB NOT NULL,
	sent_at TEXT,
	created_at TEXT NOT NULL,
	UNIQUE (invoice_id, level)
);
CREATE INDEX dunnings_invoice ON dunnings(invoice_id);
CREATE TRIGGER dunnings_immutable BEFORE UPDATE ON dunnings
WHEN NEW.invoice_id IS NOT OLD.invoice_id OR NEW.level IS NOT OLD.level OR NEW.issue_date IS NOT OLD.issue_date OR
	NEW.due_date IS NOT OLD.due_date OR NEW.open_cents IS NOT OLD.open_cents OR NEW.fee_cents IS NOT OLD.fee_cents OR
	NEW.fees_before_cents IS NOT OLD.fees_before_cents OR NEW.text IS NOT OLD.text OR NEW.pdf IS NOT OLD.pdf OR
	NEW.created_at IS NOT OLD.created_at
BEGIN SELECT RAISE(ABORT, 'Mahnungen sind unveränderlich'); END;
CREATE TRIGGER dunnings_nodelete BEFORE DELETE ON dunnings
BEGIN SELECT RAISE(ABORT, 'Mahnungen dürfen nicht gelöscht werden'); END;
`, `
-- Angebote: Entwurf → ausgestellt (Nummer aus eigenem Nummernkreis, PDF einmal erzeugt, danach unveränderlich)
-- → angenommen / abgelehnt → berechnet (Rechnung aus dem Angebot). Nach dem Ausstellen dürfen sich nur noch
-- status, invoice_id, decided_at und sent_at ändern.
CREATE TABLE quotes (
	id INTEGER PRIMARY KEY,
	number TEXT UNIQUE,
	status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','open','accepted','declined','invoiced')),
	customer_id INTEGER REFERENCES customers(id),
	cust_number TEXT NOT NULL DEFAULT '',
	cust_name TEXT NOT NULL DEFAULT '',
	cust_contact TEXT NOT NULL DEFAULT '',
	cust_street TEXT NOT NULL DEFAULT '',
	cust_zip TEXT NOT NULL DEFAULT '',
	cust_city TEXT NOT NULL DEFAULT '',
	cust_country TEXT NOT NULL DEFAULT 'DE',
	cust_email TEXT NOT NULL DEFAULT '',
	cust_vat_id TEXT NOT NULL DEFAULT '',
	cust_buyer_ref TEXT NOT NULL DEFAULT '',
	issue_date TEXT NOT NULL DEFAULT '',
	valid_until TEXT NOT NULL DEFAULT '',
	service_from TEXT NOT NULL DEFAULT '',
	service_to TEXT NOT NULL DEFAULT '',
	subject TEXT NOT NULL DEFAULT '',
	intro TEXT NOT NULL DEFAULT '',
	closing TEXT NOT NULL DEFAULT '',
	small_business INTEGER NOT NULL DEFAULT 0,
	prices_gross INTEGER NOT NULL DEFAULT 0,
	net_cents INTEGER NOT NULL DEFAULT 0,
	tax_cents INTEGER NOT NULL DEFAULT 0,
	gross_cents INTEGER NOT NULL DEFAULT 0,
	category TEXT NOT NULL DEFAULT '',
	seller_snapshot TEXT NOT NULL DEFAULT '',
	pdf BLOB,
	invoice_id INTEGER REFERENCES invoices(id) ON DELETE SET NULL,
	created_at TEXT NOT NULL,
	issued_at TEXT,
	decided_at TEXT,
	sent_at TEXT
);
CREATE INDEX quotes_status ON quotes(status);
CREATE INDEX quotes_customer ON quotes(customer_id);
CREATE TABLE quote_items (
	id INTEGER PRIMARY KEY,
	quote_id INTEGER NOT NULL REFERENCES quotes(id) ON DELETE CASCADE,
	pos INTEGER NOT NULL,
	description TEXT NOT NULL,
	quantity_milli INTEGER NOT NULL,
	unit TEXT NOT NULL DEFAULT '',
	unit_price_cents INTEGER NOT NULL,
	tax_rate_bp INTEGER NOT NULL,
	net_cents INTEGER NOT NULL
);
CREATE INDEX quote_items_quote ON quote_items(quote_id);
CREATE TRIGGER quotes_immutable BEFORE UPDATE ON quotes
WHEN OLD.issued_at IS NOT NULL AND (
	NEW.number IS NOT OLD.number OR NEW.customer_id IS NOT OLD.customer_id OR NEW.cust_number IS NOT OLD.cust_number OR
	NEW.cust_name IS NOT OLD.cust_name OR NEW.cust_contact IS NOT OLD.cust_contact OR NEW.cust_street IS NOT OLD.cust_street OR
	NEW.cust_zip IS NOT OLD.cust_zip OR NEW.cust_city IS NOT OLD.cust_city OR NEW.cust_country IS NOT OLD.cust_country OR
	NEW.cust_email IS NOT OLD.cust_email OR NEW.cust_vat_id IS NOT OLD.cust_vat_id OR NEW.cust_buyer_ref IS NOT OLD.cust_buyer_ref OR
	NEW.issue_date IS NOT OLD.issue_date OR NEW.valid_until IS NOT OLD.valid_until OR NEW.service_from IS NOT OLD.service_from OR
	NEW.service_to IS NOT OLD.service_to OR NEW.subject IS NOT OLD.subject OR NEW.intro IS NOT OLD.intro OR
	NEW.closing IS NOT OLD.closing OR NEW.small_business IS NOT OLD.small_business OR NEW.prices_gross IS NOT OLD.prices_gross OR
	NEW.net_cents IS NOT OLD.net_cents OR NEW.tax_cents IS NOT OLD.tax_cents OR NEW.gross_cents IS NOT OLD.gross_cents OR
	NEW.category IS NOT OLD.category OR NEW.seller_snapshot IS NOT OLD.seller_snapshot OR NEW.pdf IS NOT OLD.pdf OR
	NEW.created_at IS NOT OLD.created_at OR NEW.issued_at IS NOT OLD.issued_at)
BEGIN SELECT RAISE(ABORT, 'ausgestellte Angebote sind unveränderlich'); END;
CREATE TRIGGER quotes_nodelete BEFORE DELETE ON quotes WHEN OLD.issued_at IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'ausgestellte Angebote dürfen nicht gelöscht werden'); END;
CREATE TRIGGER quote_items_immutable_ins BEFORE INSERT ON quote_items
WHEN (SELECT issued_at FROM quotes WHERE id = NEW.quote_id) IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'ausgestellte Angebote sind unveränderlich'); END;
CREATE TRIGGER quote_items_immutable_upd BEFORE UPDATE ON quote_items
WHEN (SELECT issued_at FROM quotes WHERE id = OLD.quote_id) IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'ausgestellte Angebote sind unveränderlich'); END;
CREATE TRIGGER quote_items_immutable_del BEFORE DELETE ON quote_items
WHEN (SELECT issued_at FROM quotes WHERE id = OLD.quote_id) IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'ausgestellte Angebote sind unveränderlich'); END;
`, `
-- Artikelstamm: Vorlagen für Positionen. Beim Einfügen in Rechnung/Angebot werden die Werte kopiert;
-- Belege verweisen nicht auf Artikel, Änderungen am Artikel wirken also nie auf bestehende Dokumente.
CREATE TABLE articles (
	id INTEGER PRIMARY KEY,
	number TEXT UNIQUE,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	unit TEXT NOT NULL DEFAULT '',
	price_cents INTEGER NOT NULL,
	price_gross INTEGER NOT NULL DEFAULT 0,
	tax_rate_bp INTEGER NOT NULL CHECK (tax_rate_bp BETWEEN 0 AND 10000),
	archived INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX articles_name ON articles(name);
`, `
-- Firmenlogo für den Briefkopf (normalisiertes PNG). Liegt in der Datenbank, damit es im Backup ist.
CREATE TABLE logo (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	png BLOB NOT NULL,
	width INTEGER NOT NULL,
	height INTEGER NOT NULL,
	updated_at TEXT NOT NULL
);
`, `
-- Rabatte in Basispunkten (10 % = 1000): je Position und auf die Gesamtsumme. Gehören zum Beleg:
-- deshalb in die Trigger invoices_immutable und quotes_immutable aufgenommen (Trigger neu angelegt).
-- Positionen festgeschriebener Belege sind über die *_items_immutable-Trigger ohnehin vollständig gesperrt.
ALTER TABLE invoices ADD COLUMN discount_bp INTEGER NOT NULL DEFAULT 0 CHECK (discount_bp BETWEEN 0 AND 10000);
ALTER TABLE invoice_items ADD COLUMN discount_bp INTEGER NOT NULL DEFAULT 0 CHECK (discount_bp BETWEEN 0 AND 10000);
ALTER TABLE quotes ADD COLUMN discount_bp INTEGER NOT NULL DEFAULT 0 CHECK (discount_bp BETWEEN 0 AND 10000);
ALTER TABLE quote_items ADD COLUMN discount_bp INTEGER NOT NULL DEFAULT 0 CHECK (discount_bp BETWEEN 0 AND 10000);
ALTER TABLE recurring ADD COLUMN discount_bp INTEGER NOT NULL DEFAULT 0 CHECK (discount_bp BETWEEN 0 AND 10000);
DROP TRIGGER invoices_immutable;
CREATE TRIGGER invoices_immutable BEFORE UPDATE ON invoices
WHEN OLD.finalized_at IS NOT NULL AND (
	NEW.number IS NOT OLD.number OR NEW.kind IS NOT OLD.kind OR NEW.customer_id IS NOT OLD.customer_id OR
	NEW.cust_number IS NOT OLD.cust_number OR NEW.cust_name IS NOT OLD.cust_name OR NEW.cust_contact IS NOT OLD.cust_contact OR
	NEW.cust_street IS NOT OLD.cust_street OR NEW.cust_zip IS NOT OLD.cust_zip OR NEW.cust_city IS NOT OLD.cust_city OR
	NEW.cust_country IS NOT OLD.cust_country OR NEW.cust_email IS NOT OLD.cust_email OR NEW.cust_vat_id IS NOT OLD.cust_vat_id OR
	NEW.cust_buyer_ref IS NOT OLD.cust_buyer_ref OR NEW.issue_date IS NOT OLD.issue_date OR
	NEW.service_from IS NOT OLD.service_from OR NEW.service_to IS NOT OLD.service_to OR NEW.due_date IS NOT OLD.due_date OR
	NEW.subject IS NOT OLD.subject OR NEW.intro IS NOT OLD.intro OR NEW.closing IS NOT OLD.closing OR
	NEW.small_business IS NOT OLD.small_business OR NEW.prices_gross IS NOT OLD.prices_gross OR NEW.discount_bp IS NOT OLD.discount_bp OR NEW.net_cents IS NOT OLD.net_cents OR NEW.tax_cents IS NOT OLD.tax_cents OR
	NEW.gross_cents IS NOT OLD.gross_cents OR NEW.currency IS NOT OLD.currency OR NEW.cancels_id IS NOT OLD.cancels_id OR
	NEW.seller_snapshot IS NOT OLD.seller_snapshot OR NEW.pdf IS NOT OLD.pdf OR NEW.xml IS NOT OLD.xml OR
	NEW.finalized_at IS NOT OLD.finalized_at OR NEW.created_at IS NOT OLD.created_at)
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen sind unveränderlich'); END;
DROP TRIGGER quotes_immutable;
CREATE TRIGGER quotes_immutable BEFORE UPDATE ON quotes
WHEN OLD.issued_at IS NOT NULL AND (
	NEW.number IS NOT OLD.number OR NEW.customer_id IS NOT OLD.customer_id OR NEW.cust_number IS NOT OLD.cust_number OR
	NEW.cust_name IS NOT OLD.cust_name OR NEW.cust_contact IS NOT OLD.cust_contact OR NEW.cust_street IS NOT OLD.cust_street OR
	NEW.cust_zip IS NOT OLD.cust_zip OR NEW.cust_city IS NOT OLD.cust_city OR NEW.cust_country IS NOT OLD.cust_country OR
	NEW.cust_email IS NOT OLD.cust_email OR NEW.cust_vat_id IS NOT OLD.cust_vat_id OR NEW.cust_buyer_ref IS NOT OLD.cust_buyer_ref OR
	NEW.issue_date IS NOT OLD.issue_date OR NEW.valid_until IS NOT OLD.valid_until OR NEW.service_from IS NOT OLD.service_from OR
	NEW.service_to IS NOT OLD.service_to OR NEW.subject IS NOT OLD.subject OR NEW.intro IS NOT OLD.intro OR
	NEW.closing IS NOT OLD.closing OR NEW.small_business IS NOT OLD.small_business OR NEW.prices_gross IS NOT OLD.prices_gross OR NEW.discount_bp IS NOT OLD.discount_bp OR
	NEW.net_cents IS NOT OLD.net_cents OR NEW.tax_cents IS NOT OLD.tax_cents OR NEW.gross_cents IS NOT OLD.gross_cents OR
	NEW.category IS NOT OLD.category OR NEW.seller_snapshot IS NOT OLD.seller_snapshot OR NEW.pdf IS NOT OLD.pdf OR
	NEW.created_at IS NOT OLD.created_at OR NEW.issued_at IS NOT OLD.issued_at)
BEGIN SELECT RAISE(ABORT, 'ausgestellte Angebote sind unveränderlich'); END;
`, `
-- Skonto: Zahlungsbedingung „x % bei Zahlung innerhalb von n Tagen ab Rechnungsdatum“. Gehört zum Beleg
-- (§ 14 Abs. 4 Nr. 7 UStG) und damit in den Trigger invoices_immutable (neu angelegt).
ALTER TABLE invoices ADD COLUMN skonto_bp INTEGER NOT NULL DEFAULT 0 CHECK (skonto_bp BETWEEN 0 AND 9999);
ALTER TABLE invoices ADD COLUMN skonto_days INTEGER NOT NULL DEFAULT 0 CHECK (skonto_days BETWEEN 0 AND 365);
DROP TRIGGER invoices_immutable;
CREATE TRIGGER invoices_immutable BEFORE UPDATE ON invoices
WHEN OLD.finalized_at IS NOT NULL AND (
	NEW.number IS NOT OLD.number OR NEW.kind IS NOT OLD.kind OR NEW.customer_id IS NOT OLD.customer_id OR
	NEW.cust_number IS NOT OLD.cust_number OR NEW.cust_name IS NOT OLD.cust_name OR NEW.cust_contact IS NOT OLD.cust_contact OR
	NEW.cust_street IS NOT OLD.cust_street OR NEW.cust_zip IS NOT OLD.cust_zip OR NEW.cust_city IS NOT OLD.cust_city OR
	NEW.cust_country IS NOT OLD.cust_country OR NEW.cust_email IS NOT OLD.cust_email OR NEW.cust_vat_id IS NOT OLD.cust_vat_id OR
	NEW.cust_buyer_ref IS NOT OLD.cust_buyer_ref OR NEW.issue_date IS NOT OLD.issue_date OR
	NEW.service_from IS NOT OLD.service_from OR NEW.service_to IS NOT OLD.service_to OR NEW.due_date IS NOT OLD.due_date OR
	NEW.subject IS NOT OLD.subject OR NEW.intro IS NOT OLD.intro OR NEW.closing IS NOT OLD.closing OR
	NEW.small_business IS NOT OLD.small_business OR NEW.prices_gross IS NOT OLD.prices_gross OR NEW.discount_bp IS NOT OLD.discount_bp OR NEW.skonto_bp IS NOT OLD.skonto_bp OR NEW.skonto_days IS NOT OLD.skonto_days OR NEW.net_cents IS NOT OLD.net_cents OR NEW.tax_cents IS NOT OLD.tax_cents OR
	NEW.gross_cents IS NOT OLD.gross_cents OR NEW.currency IS NOT OLD.currency OR NEW.cancels_id IS NOT OLD.cancels_id OR
	NEW.seller_snapshot IS NOT OLD.seller_snapshot OR NEW.pdf IS NOT OLD.pdf OR NEW.xml IS NOT OLD.xml OR
	NEW.finalized_at IS NOT OLD.finalized_at OR NEW.created_at IS NOT OLD.created_at)
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen sind unveränderlich'); END;
-- Abzüge, die eine Rechnung ohne Zahlung schließen (bisher nur Skonto). Sie sind keine Einnahme: EÜR und
-- Auswertungen rechnen nur mit invoice_payments. net/tax: Minderung von Entgelt und Umsatzsteuer (§ 17 UStG).
CREATE TABLE invoice_deductions (
	id INTEGER PRIMARY KEY,
	invoice_id INTEGER NOT NULL UNIQUE REFERENCES invoices(id),
	kind TEXT NOT NULL CHECK (kind IN ('skonto')),
	on_date TEXT NOT NULL,
	amount_cents INTEGER NOT NULL,
	net_cents INTEGER NOT NULL,
	tax_cents INTEGER NOT NULL,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
`, `
-- Zahlungsbedingungen je Kunde. NULL = Vorgabe aus den Einstellungen; skonto_bp = 0 = für diesen Kunden kein Skonto.
ALTER TABLE customers ADD COLUMN payment_days INTEGER CHECK (payment_days IS NULL OR payment_days BETWEEN 0 AND 365);
ALTER TABLE customers ADD COLUMN skonto_bp INTEGER CHECK (skonto_bp IS NULL OR skonto_bp BETWEEN 0 AND 9999);
ALTER TABLE customers ADD COLUMN skonto_days INTEGER CHECK (skonto_days IS NULL OR skonto_days BETWEEN 0 AND 365);
`, `
-- Hinweis auf eine Steuerbefreiung bei 0-%-Positionen (§ 14 Abs. 4 Satz 1 Nr. 8 UStG), Code siehe exempt.go.
ALTER TABLE invoices ADD COLUMN tax_exempt_code TEXT NOT NULL DEFAULT '';
ALTER TABLE invoices ADD COLUMN tax_exempt_note TEXT NOT NULL DEFAULT '';
DROP TRIGGER invoices_immutable;
CREATE TRIGGER invoices_immutable BEFORE UPDATE ON invoices
WHEN OLD.finalized_at IS NOT NULL AND (
	NEW.number IS NOT OLD.number OR NEW.kind IS NOT OLD.kind OR NEW.customer_id IS NOT OLD.customer_id OR
	NEW.cust_number IS NOT OLD.cust_number OR NEW.cust_name IS NOT OLD.cust_name OR NEW.cust_contact IS NOT OLD.cust_contact OR
	NEW.cust_street IS NOT OLD.cust_street OR NEW.cust_zip IS NOT OLD.cust_zip OR NEW.cust_city IS NOT OLD.cust_city OR
	NEW.cust_country IS NOT OLD.cust_country OR NEW.cust_email IS NOT OLD.cust_email OR NEW.cust_vat_id IS NOT OLD.cust_vat_id OR
	NEW.cust_buyer_ref IS NOT OLD.cust_buyer_ref OR NEW.issue_date IS NOT OLD.issue_date OR
	NEW.service_from IS NOT OLD.service_from OR NEW.service_to IS NOT OLD.service_to OR NEW.due_date IS NOT OLD.due_date OR
	NEW.subject IS NOT OLD.subject OR NEW.intro IS NOT OLD.intro OR NEW.closing IS NOT OLD.closing OR
	NEW.small_business IS NOT OLD.small_business OR NEW.prices_gross IS NOT OLD.prices_gross OR NEW.discount_bp IS NOT OLD.discount_bp OR NEW.skonto_bp IS NOT OLD.skonto_bp OR NEW.skonto_days IS NOT OLD.skonto_days OR
	NEW.tax_exempt_code IS NOT OLD.tax_exempt_code OR NEW.tax_exempt_note IS NOT OLD.tax_exempt_note OR NEW.net_cents IS NOT OLD.net_cents OR NEW.tax_cents IS NOT OLD.tax_cents OR
	NEW.gross_cents IS NOT OLD.gross_cents OR NEW.currency IS NOT OLD.currency OR NEW.cancels_id IS NOT OLD.cancels_id OR
	NEW.seller_snapshot IS NOT OLD.seller_snapshot OR NEW.pdf IS NOT OLD.pdf OR NEW.xml IS NOT OLD.xml OR
	NEW.finalized_at IS NOT OLD.finalized_at OR NEW.created_at IS NOT OLD.created_at)
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen sind unveränderlich'); END;
`, `
-- Lieferanten als eigene Kontakte. receipts.supplier bleibt der Name, wie er auf dem Beleg steht;
-- receipts.supplier_id verknüpft mit dem Kontakt. Aliase entstehen beim Zusammenführen (andere Schreibweisen).
CREATE TABLE suppliers (
	id INTEGER PRIMARY KEY,
	number TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL CHECK (trim(name) <> ''),
	contact TEXT NOT NULL DEFAULT '',
	street TEXT NOT NULL DEFAULT '',
	zip TEXT NOT NULL DEFAULT '',
	city TEXT NOT NULL DEFAULT '',
	country TEXT NOT NULL DEFAULT 'DE',
	email TEXT NOT NULL DEFAULT '',
	phone TEXT NOT NULL DEFAULT '',
	vat_id TEXT NOT NULL DEFAULT '',
	iban TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	archived INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX suppliers_name ON suppliers(name COLLATE NOCASE);
CREATE TABLE supplier_aliases (
	name TEXT NOT NULL PRIMARY KEY COLLATE NOCASE,
	supplier_id INTEGER NOT NULL REFERENCES suppliers(id) ON DELETE CASCADE
);
ALTER TABLE receipts ADD COLUMN supplier_id INTEGER REFERENCES suppliers(id);
CREATE INDEX receipts_supplier ON receipts(supplier_id);
-- bisherige Lieferanten (Namen aus Ausgabenbelegen) übernehmen, je Schreibweise ohne Groß/klein einer
INSERT INTO suppliers(number, name, vat_id, created_at)
	SELECT printf('L-%05d', ROW_NUMBER() OVER (ORDER BY MIN(id))), trim(supplier),
		COALESCE(MAX(NULLIF(supplier_vat_id, '')), ''), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
	FROM receipts WHERE kind = 'expense' AND trim(supplier) <> '' GROUP BY trim(supplier) COLLATE NOCASE;
INSERT INTO number_counters(key, next) SELECT 'supplier', COUNT(*) + 1 FROM suppliers WHERE (SELECT COUNT(*) FROM suppliers) > 0;
UPDATE receipts SET supplier_id = (SELECT id FROM suppliers s WHERE s.name = trim(receipts.supplier) COLLATE NOCASE)
	WHERE kind = 'expense' AND trim(supplier) <> '';
`, `
-- Regeln für Zahlungseingänge: Leistungszeitraum (''=Buchungstag, 'month'=Kalendermonat der Buchung)
-- und automatischer Versand der festgeschriebenen Rechnung per E-Mail.
ALTER TABLE rules ADD COLUMN service_period TEXT NOT NULL DEFAULT '';
ALTER TABLE rules ADD COLUMN auto_send INTEGER NOT NULL DEFAULT 0;
`, `
-- Rechnungen, die automatisch versendet werden sollten, bei denen das aber nicht ging (Hinweisliste).
-- Bewusst eigene Tabelle: Arbeitsstand, kein Teil des Belegs (invoices bleibt unberührt).
CREATE TABLE pending_sends (
	invoice_id INTEGER PRIMARY KEY REFERENCES invoices(id) ON DELETE CASCADE,
	problem TEXT NOT NULL,
	created_at TEXT NOT NULL
);
`, `
-- Angaben für die Steuerschätzung je Jahr (privat; bewusst nicht in settings, das im
-- Absender-Schnappschuss festgeschriebener Rechnungen landet).
CREATE TABLE tax_profiles (
	year INTEGER PRIMARY KEY,
	data TEXT NOT NULL
);
`, `
-- Regeln: erwarteter Zahlungsrhythmus in Monaten (0 = keine Erwartung) und Toleranz in Tagen,
-- für den Hinweis „erwartete Zahlung ausgeblieben“ (z. B. gekündigter Dauerauftrag).
ALTER TABLE rules ADD COLUMN expect_months INTEGER NOT NULL DEFAULT 0;
ALTER TABLE rules ADD COLUMN grace_days INTEGER NOT NULL DEFAULT 7;
`, `
-- Forderungsausfall (§ 17 Abs. 2 Nr. 1 UStG): uneinbringlicher Rest einer Rechnung, wie Skonto ein Abzug ohne
-- Zahlung. Die CHECK-Bedingung lässt sich in SQLite nicht ändern, daher wird die Tabelle neu angelegt.
CREATE TABLE invoice_deductions_new (
	id INTEGER PRIMARY KEY,
	invoice_id INTEGER NOT NULL UNIQUE REFERENCES invoices(id),
	kind TEXT NOT NULL CHECK (kind IN ('skonto','bad_debt')),
	on_date TEXT NOT NULL,
	amount_cents INTEGER NOT NULL,
	net_cents INTEGER NOT NULL,
	tax_cents INTEGER NOT NULL,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
INSERT INTO invoice_deductions_new SELECT id, invoice_id, kind, on_date, amount_cents, net_cents, tax_cents, note, created_at FROM invoice_deductions;
DROP TABLE invoice_deductions;
ALTER TABLE invoice_deductions_new RENAME TO invoice_deductions;
`, `
-- Postausgang: Versandprotokoll für alle Dokumentarten (Rechnung, Mahnung, Angebot) mit Cc, Bcc und Anhängen.
-- doc_kind '' = Eintrag von vor dieser Änderung (Rechnung oder Mahnung, nicht unterscheidbar).
ALTER TABLE email_log ADD COLUMN doc_kind TEXT NOT NULL DEFAULT '' CHECK (doc_kind IN ('', 'invoice', 'dunning', 'quote'));
ALTER TABLE email_log ADD COLUMN quote_id INTEGER REFERENCES quotes(id);
ALTER TABLE email_log ADD COLUMN dunning_id INTEGER REFERENCES dunnings(id);
ALTER TABLE email_log ADD COLUMN cc TEXT NOT NULL DEFAULT '';
ALTER TABLE email_log ADD COLUMN bcc TEXT NOT NULL DEFAULT '';
ALTER TABLE email_log ADD COLUMN attachments TEXT NOT NULL DEFAULT '';
CREATE INDEX email_log_sent ON email_log(sent_at);
`, `
-- Rolle: admin = alles, reader = nur lesen (z. B. Steuerberatung)
ALTER TABLE users ADD COLUMN role TEXT NOT NULL DEFAULT 'admin' CHECK (role IN ('admin','reader'));
`, `
-- Kundenportal: geheime Links (nur der Hash wird gespeichert) für alle Dokumente eines Kunden oder ein Dokument
CREATE TABLE portal_links (
	id INTEGER PRIMARY KEY,
	token_hash TEXT NOT NULL UNIQUE,
	kind TEXT NOT NULL CHECK (kind IN ('customer','invoice','quote','dunning')),
	customer_id INTEGER REFERENCES customers(id),
	invoice_id INTEGER REFERENCES invoices(id),
	quote_id INTEGER REFERENCES quotes(id),
	dunning_id INTEGER REFERENCES dunnings(id),
	expires_on TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	created_by TEXT NOT NULL DEFAULT '',
	revoked_at TEXT NOT NULL DEFAULT '',
	last_used_at TEXT NOT NULL DEFAULT '',
	uses INTEGER NOT NULL DEFAULT 0,
	CHECK ((kind = 'customer') = (customer_id IS NOT NULL)),
	CHECK ((kind = 'invoice') = (invoice_id IS NOT NULL)),
	CHECK ((kind = 'quote') = (quote_id IS NOT NULL)),
	CHECK ((kind = 'dunning') = (dunning_id IS NOT NULL))
);
CREATE INDEX portal_links_customer ON portal_links(customer_id);
CREATE INDEX portal_links_invoice ON portal_links(invoice_id);
CREATE INDEX portal_links_quote ON portal_links(quote_id);
`, `
-- Stripe: frühester Tag, ab dem schon abgerufen wurde (JJJJ-MM-TT). Liegt „Übernehmen ab“ davor, holt der
-- nächste Abruf ab diesem Tag nach. Leer bei bestehenden Installationen = unbekannt, einmal ab „Übernehmen ab“.
ALTER TABLE stripe_state ADD COLUMN fetched_from TEXT NOT NULL DEFAULT '';
`, `
-- Gestaltung der Dokumente: Briefpapier (JPEG, ganze A4-Seite) für die erste und die Folgeseiten und eigene
-- Schriften (TrueType). Liegen in der Datenbank, damit sie im Backup sind.
CREATE TABLE design_assets (
	name TEXT PRIMARY KEY CHECK (name IN ('letterhead_first','letterhead_follow','font_regular','font_bold')),
	data BLOB NOT NULL,
	mime TEXT NOT NULL,
	width INTEGER NOT NULL DEFAULT 0,
	height INTEGER NOT NULL DEFAULT 0,
	label TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);
`, `
-- Textvorlagen: mehrere Sätze aus Betreff, Einleitung und Schlusstext je Dokumentart, beim Bearbeiten eines
-- Entwurfs wählbar. Festgeschriebene Dokumente behalten ihre Texte (Spalten in invoices/quotes).
CREATE TABLE doc_templates (
	id INTEGER PRIMARY KEY,
	kind TEXT NOT NULL CHECK (kind IN ('invoice','quote')),
	name TEXT NOT NULL,
	subject TEXT NOT NULL DEFAULT '',
	intro TEXT NOT NULL DEFAULT '',
	closing TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (kind, name)
);
`, `
-- Eigene Datenfelder an Kunden und Lieferanten (z. B. Bestellnummer, Projekt-Kürzel). on_documents: Wert eines
-- Kundenfelds steht im Infoblock von Rechnung und Angebot. Dort gehört er zum Beleg: Rechnungen und Angebote speichern
-- die Werte beim Übernehmen des Kunden in cust_fields (JSON [{"l": Bezeichnung, "v": Wert}]), deshalb in den Triggern.
CREATE TABLE custom_fields (
	id INTEGER PRIMARY KEY,
	entity TEXT NOT NULL CHECK (entity IN ('customer','supplier')),
	label TEXT NOT NULL CHECK (trim(label) <> ''),
	on_documents INTEGER NOT NULL DEFAULT 0 CHECK (on_documents IN (0,1)),
	position INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	UNIQUE (entity, label),
	CHECK (entity = 'customer' OR on_documents = 0)
);
CREATE TABLE custom_values (
	field_id INTEGER NOT NULL REFERENCES custom_fields(id),
	entity_id INTEGER NOT NULL,
	value TEXT NOT NULL,
	PRIMARY KEY (field_id, entity_id)
);
CREATE INDEX custom_values_entity ON custom_values(entity_id);
ALTER TABLE invoices ADD COLUMN cust_fields TEXT NOT NULL DEFAULT '';
ALTER TABLE quotes ADD COLUMN cust_fields TEXT NOT NULL DEFAULT '';
DROP TRIGGER invoices_immutable;
CREATE TRIGGER invoices_immutable BEFORE UPDATE ON invoices
WHEN OLD.finalized_at IS NOT NULL AND (
	NEW.number IS NOT OLD.number OR NEW.kind IS NOT OLD.kind OR NEW.customer_id IS NOT OLD.customer_id OR
	NEW.cust_number IS NOT OLD.cust_number OR NEW.cust_name IS NOT OLD.cust_name OR NEW.cust_contact IS NOT OLD.cust_contact OR
	NEW.cust_street IS NOT OLD.cust_street OR NEW.cust_zip IS NOT OLD.cust_zip OR NEW.cust_city IS NOT OLD.cust_city OR
	NEW.cust_country IS NOT OLD.cust_country OR NEW.cust_email IS NOT OLD.cust_email OR NEW.cust_vat_id IS NOT OLD.cust_vat_id OR
	NEW.cust_buyer_ref IS NOT OLD.cust_buyer_ref OR NEW.cust_fields IS NOT OLD.cust_fields OR NEW.issue_date IS NOT OLD.issue_date OR
	NEW.service_from IS NOT OLD.service_from OR NEW.service_to IS NOT OLD.service_to OR NEW.due_date IS NOT OLD.due_date OR
	NEW.subject IS NOT OLD.subject OR NEW.intro IS NOT OLD.intro OR NEW.closing IS NOT OLD.closing OR
	NEW.small_business IS NOT OLD.small_business OR NEW.prices_gross IS NOT OLD.prices_gross OR NEW.discount_bp IS NOT OLD.discount_bp OR NEW.skonto_bp IS NOT OLD.skonto_bp OR NEW.skonto_days IS NOT OLD.skonto_days OR
	NEW.tax_exempt_code IS NOT OLD.tax_exempt_code OR NEW.tax_exempt_note IS NOT OLD.tax_exempt_note OR NEW.net_cents IS NOT OLD.net_cents OR NEW.tax_cents IS NOT OLD.tax_cents OR
	NEW.gross_cents IS NOT OLD.gross_cents OR NEW.currency IS NOT OLD.currency OR NEW.cancels_id IS NOT OLD.cancels_id OR
	NEW.seller_snapshot IS NOT OLD.seller_snapshot OR NEW.pdf IS NOT OLD.pdf OR NEW.xml IS NOT OLD.xml OR
	NEW.finalized_at IS NOT OLD.finalized_at OR NEW.created_at IS NOT OLD.created_at)
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen sind unveränderlich'); END;
DROP TRIGGER quotes_immutable;
CREATE TRIGGER quotes_immutable BEFORE UPDATE ON quotes
WHEN OLD.issued_at IS NOT NULL AND (
	NEW.number IS NOT OLD.number OR NEW.customer_id IS NOT OLD.customer_id OR NEW.cust_number IS NOT OLD.cust_number OR
	NEW.cust_name IS NOT OLD.cust_name OR NEW.cust_contact IS NOT OLD.cust_contact OR NEW.cust_street IS NOT OLD.cust_street OR
	NEW.cust_zip IS NOT OLD.cust_zip OR NEW.cust_city IS NOT OLD.cust_city OR NEW.cust_country IS NOT OLD.cust_country OR
	NEW.cust_email IS NOT OLD.cust_email OR NEW.cust_vat_id IS NOT OLD.cust_vat_id OR NEW.cust_buyer_ref IS NOT OLD.cust_buyer_ref OR NEW.cust_fields IS NOT OLD.cust_fields OR
	NEW.issue_date IS NOT OLD.issue_date OR NEW.valid_until IS NOT OLD.valid_until OR NEW.service_from IS NOT OLD.service_from OR
	NEW.service_to IS NOT OLD.service_to OR NEW.subject IS NOT OLD.subject OR NEW.intro IS NOT OLD.intro OR
	NEW.closing IS NOT OLD.closing OR NEW.small_business IS NOT OLD.small_business OR NEW.prices_gross IS NOT OLD.prices_gross OR NEW.discount_bp IS NOT OLD.discount_bp OR
	NEW.net_cents IS NOT OLD.net_cents OR NEW.tax_cents IS NOT OLD.tax_cents OR NEW.gross_cents IS NOT OLD.gross_cents OR
	NEW.category IS NOT OLD.category OR NEW.seller_snapshot IS NOT OLD.seller_snapshot OR NEW.pdf IS NOT OLD.pdf OR
	NEW.created_at IS NOT OLD.created_at OR NEW.issued_at IS NOT OLD.issued_at)
BEGIN SELECT RAISE(ABORT, 'ausgestellte Angebote sind unveränderlich'); END;
`, `
-- Projekte und Zeiterfassung. Projekte bündeln Rechnungen, Angebote und Belege (project_docs, reine Zuordnung für
-- die Übersicht – bewusst nicht in invoices/quotes, damit festgeschriebene Belege unberührt bleiben). Zeiteinträge
-- mit started_at laufen noch (Stoppuhr, höchstens einer); invoice_id = abgerechnet mit dieser Rechnung.
CREATE TABLE projects (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL CHECK (trim(name) <> ''),
	customer_id INTEGER REFERENCES customers(id),
	status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','paused','done')),
	description TEXT NOT NULL DEFAULT '',
	hourly_rate_cents INTEGER NOT NULL DEFAULT 0 CHECK (hourly_rate_cents >= 0),
	budget_cents INTEGER NOT NULL DEFAULT 0 CHECK (budget_cents >= 0),
	budget_minutes INTEGER NOT NULL DEFAULT 0 CHECK (budget_minutes >= 0),
	increment_minutes INTEGER NOT NULL DEFAULT 1 CHECK (increment_minutes IN (1,5,6,10,15,30,60)),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX projects_customer ON projects(customer_id);
CREATE TABLE project_tasks (
	id INTEGER PRIMARY KEY,
	project_id INTEGER NOT NULL REFERENCES projects(id),
	title TEXT NOT NULL CHECK (trim(title) <> ''),
	done_at TEXT NOT NULL DEFAULT '',
	position INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX project_tasks_project ON project_tasks(project_id);
CREATE TABLE time_entries (
	id INTEGER PRIMARY KEY,
	project_id INTEGER NOT NULL REFERENCES projects(id),
	task_id INTEGER REFERENCES project_tasks(id),
	entry_date TEXT NOT NULL,
	minutes INTEGER NOT NULL CHECK (minutes BETWEEN 0 AND 1440),
	note TEXT NOT NULL DEFAULT '',
	billable INTEGER NOT NULL DEFAULT 1 CHECK (billable IN (0,1)),
	started_at TEXT,
	invoice_id INTEGER REFERENCES invoices(id),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	CHECK (started_at IS NOT NULL OR minutes > 0),
	CHECK (started_at IS NULL OR invoice_id IS NULL)
);
CREATE INDEX time_entries_project ON time_entries(project_id, entry_date);
CREATE INDEX time_entries_date ON time_entries(entry_date);
CREATE INDEX time_entries_invoice ON time_entries(invoice_id);
CREATE UNIQUE INDEX time_entries_running ON time_entries((1)) WHERE started_at IS NOT NULL;
CREATE TABLE project_docs (
	kind TEXT NOT NULL CHECK (kind IN ('invoice','quote','receipt')),
	doc_id INTEGER NOT NULL,
	project_id INTEGER NOT NULL REFERENCES projects(id),
	PRIMARY KEY (kind, doc_id)
);
CREATE INDEX project_docs_project ON project_docs(project_id);
`, `
-- Stundennachweis: beim Festschreiben einmal erzeugt und gespeichert (wie das Rechnungs-PDF, nie neu gerendert).
CREATE TABLE invoice_timesheets (
	invoice_id INTEGER PRIMARY KEY REFERENCES invoices(id),
	pdf BLOB NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TRIGGER invoice_timesheets_no_update BEFORE UPDATE ON invoice_timesheets
BEGIN SELECT RAISE(ABORT, 'Stundennachweise sind unveränderlich'); END;
CREATE TRIGGER invoice_timesheets_no_delete BEFORE DELETE ON invoice_timesheets
BEGIN SELECT RAISE(ABORT, 'Stundennachweise sind unveränderlich'); END;
-- Weiterberechnete Ausgabenbelege: Rechnung, mit der der Beleg dem Kunden berechnet wurde.
ALTER TABLE receipts ADD COLUMN rebill_invoice_id INTEGER REFERENCES invoices(id);
CREATE INDEX receipts_rebill ON receipts(rebill_invoice_id);
-- Zeiteinträge aus anderen Programmen (API): eigene ID macht das Anlegen wiederholbar.
ALTER TABLE time_entries ADD COLUMN external_ref TEXT;
CREATE UNIQUE INDEX time_entries_external ON time_entries(external_ref) WHERE external_ref IS NOT NULL;
`, `
-- Weitere Ansprechpartner an Kunden und Lieferanten (zusätzlich zum Feld „Ansprechpartner“ des Kontakts).
-- copy_docs: E-Mail-Adresse beim Versand von Rechnung, Angebot und Mahnung als Kopie (Cc) vorschlagen.
CREATE TABLE contact_persons (
	id INTEGER PRIMARY KEY,
	entity TEXT NOT NULL CHECK (entity IN ('customer','supplier')),
	entity_id INTEGER NOT NULL,
	name TEXT NOT NULL CHECK (trim(name) <> ''),
	role TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT '',
	phone TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	copy_docs INTEGER NOT NULL DEFAULT 0 CHECK (copy_docs IN (0,1)),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX contact_persons_entity ON contact_persons(entity, entity_id);
`, `
-- Volltextsuche im Belegarchiv: Angaben des Belegs und Text seiner Dateien (PDF-Textebene, XML) in einem FTS5-Index
-- (rowid = Beleg-ID). receipt_files.text NULL = noch nicht gelesen (wird beim Start nachgeholt). Trigger halten den
-- Index bei jeder Änderung aktuell, egal auf welchem Weg der Beleg entsteht.
ALTER TABLE receipt_files ADD COLUMN text TEXT;
CREATE VIRTUAL TABLE receipt_fts USING fts5(content, tokenize = 'unicode61 remove_diacritics 2');
INSERT INTO receipt_fts(rowid, content) SELECT r.id, (SELECT x.number || ' ' || x.supplier || ' ' || x.description || ' ' || x.external_no || ' ' || x.notes || ' ' ||
		COALESCE((SELECT group_concat(f.name || ' ' || COALESCE(f.text, ''), ' ') FROM receipt_files f WHERE f.receipt_id = x.id), '')
		FROM receipts x WHERE x.id = r.id) FROM receipts r;
CREATE TRIGGER receipt_fts_ins AFTER INSERT ON receipts BEGIN DELETE FROM receipt_fts WHERE rowid = NEW.id; INSERT INTO receipt_fts(rowid, content) SELECT NEW.id, (SELECT r.number || ' ' || r.supplier || ' ' || r.description || ' ' || r.external_no || ' ' || r.notes || ' ' ||
		COALESCE((SELECT group_concat(f.name || ' ' || COALESCE(f.text, ''), ' ') FROM receipt_files f WHERE f.receipt_id = r.id), '')
		FROM receipts r WHERE r.id = NEW.id) WHERE EXISTS (SELECT 1 FROM receipts WHERE id = NEW.id); END;
CREATE TRIGGER receipt_fts_upd AFTER UPDATE OF number, supplier, description, external_no, notes ON receipts BEGIN DELETE FROM receipt_fts WHERE rowid = NEW.id; INSERT INTO receipt_fts(rowid, content) SELECT NEW.id, (SELECT r.number || ' ' || r.supplier || ' ' || r.description || ' ' || r.external_no || ' ' || r.notes || ' ' ||
		COALESCE((SELECT group_concat(f.name || ' ' || COALESCE(f.text, ''), ' ') FROM receipt_files f WHERE f.receipt_id = r.id), '')
		FROM receipts r WHERE r.id = NEW.id) WHERE EXISTS (SELECT 1 FROM receipts WHERE id = NEW.id); END;
CREATE TRIGGER receipt_fts_del AFTER DELETE ON receipts BEGIN DELETE FROM receipt_fts WHERE rowid = OLD.id; END;
CREATE TRIGGER receipt_files_fts_ins AFTER INSERT ON receipt_files BEGIN DELETE FROM receipt_fts WHERE rowid = NEW.receipt_id; INSERT INTO receipt_fts(rowid, content) SELECT NEW.receipt_id, (SELECT r.number || ' ' || r.supplier || ' ' || r.description || ' ' || r.external_no || ' ' || r.notes || ' ' ||
		COALESCE((SELECT group_concat(f.name || ' ' || COALESCE(f.text, ''), ' ') FROM receipt_files f WHERE f.receipt_id = r.id), '')
		FROM receipts r WHERE r.id = NEW.receipt_id) WHERE EXISTS (SELECT 1 FROM receipts WHERE id = NEW.receipt_id); END;
CREATE TRIGGER receipt_files_fts_upd AFTER UPDATE OF text, name ON receipt_files BEGIN DELETE FROM receipt_fts WHERE rowid = NEW.receipt_id; INSERT INTO receipt_fts(rowid, content) SELECT NEW.receipt_id, (SELECT r.number || ' ' || r.supplier || ' ' || r.description || ' ' || r.external_no || ' ' || r.notes || ' ' ||
		COALESCE((SELECT group_concat(f.name || ' ' || COALESCE(f.text, ''), ' ') FROM receipt_files f WHERE f.receipt_id = r.id), '')
		FROM receipts r WHERE r.id = NEW.receipt_id) WHERE EXISTS (SELECT 1 FROM receipts WHERE id = NEW.receipt_id); END;
CREATE TRIGGER receipt_files_fts_del AFTER DELETE ON receipt_files BEGIN DELETE FROM receipt_fts WHERE rowid = OLD.receipt_id; INSERT INTO receipt_fts(rowid, content) SELECT OLD.receipt_id, (SELECT r.number || ' ' || r.supplier || ' ' || r.description || ' ' || r.external_no || ' ' || r.notes || ' ' ||
		COALESCE((SELECT group_concat(f.name || ' ' || COALESCE(f.text, ''), ' ') FROM receipt_files f WHERE f.receipt_id = r.id), '')
		FROM receipts r WHERE r.id = OLD.receipt_id) WHERE EXISTS (SELECT 1 FROM receipts WHERE id = OLD.receipt_id); END;
`, `
-- Abschlags- und Schlussrechnungen: doc_type '' = normale Rechnung, 'deposit' = Abschlagsrechnung (E-Rechnung 326),
-- 'final' = Schlussrechnung (380). Die Schlussrechnung zieht die Abschläge als feste Positionen mit
-- invoice_items.deposit_id ab (je Steuersatz eine). quote_id: Angebot, aus dem eine Abschlagsrechnung entstand.
-- Beide Spalten gehören zum Beleg und stehen deshalb im Trigger invoices_immutable (neu angelegt).
ALTER TABLE invoices ADD COLUMN doc_type TEXT NOT NULL DEFAULT '' CHECK (doc_type IN ('', 'deposit', 'final'));
ALTER TABLE invoices ADD COLUMN quote_id INTEGER REFERENCES quotes(id);
ALTER TABLE invoice_items ADD COLUMN deposit_id INTEGER REFERENCES invoices(id);
CREATE INDEX invoice_items_deposit ON invoice_items(deposit_id) WHERE deposit_id IS NOT NULL;
CREATE INDEX invoices_quote ON invoices(quote_id) WHERE quote_id IS NOT NULL;
DROP TRIGGER invoices_immutable;
CREATE TRIGGER invoices_immutable BEFORE UPDATE ON invoices
WHEN OLD.finalized_at IS NOT NULL AND (
	NEW.number IS NOT OLD.number OR NEW.kind IS NOT OLD.kind OR NEW.customer_id IS NOT OLD.customer_id OR
	NEW.cust_number IS NOT OLD.cust_number OR NEW.cust_name IS NOT OLD.cust_name OR NEW.cust_contact IS NOT OLD.cust_contact OR
	NEW.cust_street IS NOT OLD.cust_street OR NEW.cust_zip IS NOT OLD.cust_zip OR NEW.cust_city IS NOT OLD.cust_city OR
	NEW.cust_country IS NOT OLD.cust_country OR NEW.cust_email IS NOT OLD.cust_email OR NEW.cust_vat_id IS NOT OLD.cust_vat_id OR
	NEW.cust_buyer_ref IS NOT OLD.cust_buyer_ref OR NEW.cust_fields IS NOT OLD.cust_fields OR NEW.issue_date IS NOT OLD.issue_date OR
	NEW.service_from IS NOT OLD.service_from OR NEW.service_to IS NOT OLD.service_to OR NEW.due_date IS NOT OLD.due_date OR
	NEW.subject IS NOT OLD.subject OR NEW.intro IS NOT OLD.intro OR NEW.closing IS NOT OLD.closing OR
	NEW.small_business IS NOT OLD.small_business OR NEW.prices_gross IS NOT OLD.prices_gross OR NEW.discount_bp IS NOT OLD.discount_bp OR NEW.skonto_bp IS NOT OLD.skonto_bp OR NEW.skonto_days IS NOT OLD.skonto_days OR
	NEW.tax_exempt_code IS NOT OLD.tax_exempt_code OR NEW.tax_exempt_note IS NOT OLD.tax_exempt_note OR NEW.net_cents IS NOT OLD.net_cents OR NEW.tax_cents IS NOT OLD.tax_cents OR
	NEW.gross_cents IS NOT OLD.gross_cents OR NEW.currency IS NOT OLD.currency OR NEW.cancels_id IS NOT OLD.cancels_id OR
	NEW.seller_snapshot IS NOT OLD.seller_snapshot OR NEW.pdf IS NOT OLD.pdf OR NEW.xml IS NOT OLD.xml OR
	NEW.finalized_at IS NOT OLD.finalized_at OR NEW.created_at IS NOT OLD.created_at OR
	NEW.doc_type IS NOT OLD.doc_type OR NEW.quote_id IS NOT OLD.quote_id)
BEGIN SELECT RAISE(ABORT, 'festgeschriebene Rechnungen sind unveränderlich'); END;
`, `
-- Festgeschriebene Rechnungen über 0 € (z. B. Schlussrechnung, deren Abschläge alles abdecken) sind erledigt:
-- Sie blieben sonst für immer offen und würden überfällig. Neue werden beim Festschreiben so gesetzt.
UPDATE invoices SET status = 'paid', paid_at = issue_date
	WHERE finalized_at IS NOT NULL AND kind = 'invoice' AND status = 'open' AND gross_cents = 0
	AND NOT EXISTS (SELECT 1 FROM invoice_payments p WHERE p.invoice_id = invoices.id);
`, `
-- Kleinunternehmer-Status je Zeitraum: Wechsel „ab valid_from gilt small_business“ (smallbusiness.go). Ohne Eintrag
-- gilt die Einstellung für alle Zeiträume.
CREATE TABLE small_business_changes (
	valid_from TEXT PRIMARY KEY CHECK (valid_from GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
	small_business INTEGER NOT NULL CHECK (small_business IN (0, 1)),
	created_at TEXT NOT NULL
);
`, `
-- Programmversionen: wann welche Release-Version zum ersten Mal gestartet wurde (Verfahrensdokumentation; GoBD:
-- Änderungen am eingesetzten Programm nachvollziehbar). Einträge werden nie geändert oder gelöscht.
CREATE TABLE app_versions (
	version TEXT PRIMARY KEY,
	first_started_at TEXT NOT NULL
);
CREATE TRIGGER app_versions_no_update BEFORE UPDATE ON app_versions
BEGIN SELECT RAISE(ABORT, 'Programmversionen sind unveränderlich'); END;
CREATE TRIGGER app_versions_no_delete BEFORE DELETE ON app_versions
BEGIN SELECT RAISE(ABORT, 'Programmversionen sind unveränderlich'); END;
`}

// ValidationError ist ein Eingabefehler, den der Nutzer beheben kann (HTTP 400).
type ValidationError struct{ Msg string }

func (e ValidationError) Error() string { return e.Msg }

func invalidf(format string, args ...any) error {
	return ValidationError{fmt.Sprintf(format, args...)}
}
