# Funktionsübersicht und Abdeckung

Was Lösungen für Rechnungen und Buchhaltung kleiner Firmen typischerweise bieten, und wie weit Billbird das schon
abdeckt. Alles mit ❌ oder 🟡 ist ein offenes To-do bzw. eine Idee. Die Liste dient der Planung: Bei jeder Funktion stehen der Stand, die Wichtigkeit
(für eine kleine Firma bzw. Selbstständige mit einem Benutzer, selbst gehostet) und eine grobe Aufwandsschätzung.

Stand: 9. Dezember 2026

## Legende

| Zeichen | Stand |
|---|---|
| ✅ | vorhanden |
| 🟡 | teilweise vorhanden (siehe Notiz) |
| ❌ | fehlt |
| ➖ | bewusst nicht geplant oder für den Einsatzzweck nicht nötig |

**Wichtigkeit:** **hoch** = gesetzlich nötig oder täglich gebraucht · **mittel** = spart spürbar Arbeit ·
**niedrig** = nett, aber verzichtbar

**Aufwand** (inkl. Tests): **XS** < ½ Tag · **S** ≈ 1 Tag · **M** 2–4 Tage · **L** 1–2 Wochen · **XL** > 2 Wochen

---

## 1. Rechnungen

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Rechnungen erstellen, beliebig viele Positionen | ✅ | hoch | – | |
| PDF herunterladen und per E-Mail versenden | ✅ | hoch | – | SMTP, Versandprotokoll, Kopie an sich selbst |
| Rechtssichere Stornierung (Stornorechnung) | ✅ | hoch | – | festgeschriebene Rechnungen unveränderlich |
| Zahlungsziel zentral festlegen | ✅ | mittel | – | |
| Nummernkreise einstellbar | ✅ | mittel | – | Präfix mit `{JJJJ}`, lückenlos |
| Wiederkehrende Rechnungen | ✅ | hoch | – | inkl. automatischem Festschreiben und Versand |
| Filterbare Rechnungsübersicht | ✅ | mittel | – | Reiter nach Status, Suche (Nummer, Kunde, Betreff, externe ID, Positionen, Betrag), Filter nach Kunde/Jahr/Zeitraum, Summe und offener Betrag ohne Entwürfe, CSV mit demselben Filter ([Handbuch](rechnungen.md)) |
| CSV-Export aller Rechnungen | ✅ | mittel | – | auch gefiltert |
| E-Rechnung als XML (EN 16931) | ✅ | hoch | – | UN/CEFACT CII |
| ZUGFeRD als formal gültiges PDF/A-3 | ✅ | hoch | – | PDF/A-3b mit factur-x.xml, XMP mit Factur-X-Schema, sRGB-Ausgabeprofil, Dokument-ID; strukturell getestet, Prüfung mit externem Validator empfohlen (siehe Rechtliches) |
| XRechnung (für öffentliche Auftraggeber, Leitweg-ID) | ❌ | niedrig–mittel | M | nur nötig bei Behörden als Kunden |
| Zahlung per QR-Code (GiroCode) | ✅ | mittel | – | auf dem PDF |
| Bezahl-Link (Online-Zahlung) im Dokument | ❌ | niedrig | M | Zahlungsdienst-Anbindung (nur lesend) ist vorhanden; Link-Erzeugung bräuchte Schreibrechte |
| Brutto- und Nettorechnungen (Preiseingabe brutto) | ✅ | mittel | – | je Rechnung wählbar, Steuer je Satz herausgerechnet, auch über die API |
| Pflichtangaben vor dem Festschreiben prüfen | ✅ | hoch | – | u. a. vollständige Empfängeranschrift über 250 € brutto |
| Rechnung aus Kopie einer früheren erstellen | ✅ | mittel | – | |
| Rabatte, Zuschläge und Skonto (Zahlungsbedingung „x % bei Zahlung bis …“) | 🟡 | mittel | M | Rabatte ✅, Skonto ✅ (Vorgabe in den Einstellungen, je Rechnung änderbar; PDF-Hinweis, `#SKONTO#` in der E-Rechnung; Abzug automatisch beim Bankabgleich oder von Hand, keine Einnahme in der EÜR, Aufteilung Netto/USt nach § 17 UStG); es fehlen Zuschläge |
| Zahlungsbedingungen je Kunde (abweichendes Zahlungsziel, Skonto) | ✅ | mittel | – | Zahlungsziel und Skonto (wie Vorgabe / keins / eigenes) im Kundenformular; gilt für neue Rechnungen aus Formular, Angebot, Vorlage und API; Übernahme beim Kundenwechsel im Entwurf |
| Textbausteine für Einleitung, Schluss und Positionen | 🟡 | niedrig | S | Platzhalter in Texten vorhanden, keine wiederverwendbare Bausteinliste |
| Steuerbefreite Umsätze (§ 4 UStG) mit automatischem Hinweistext | ✅ | mittel | – | Grund je Rechnung (Liste häufiger Fälle oder eigener Text) mit Vorgabe in den Einstellungen; Pflicht beim Festschreiben bei 0-%-Positionen; Kategorie E mit Befreiungsgrund bzw. Z für § 12 Abs. 3 in der E-Rechnung ([Rechtliches](rechtliches.md)) |
| Gutschrift im Gutschriftverfahren (Leistungsempfänger rechnet ab) | ❌ | niedrig | M | eigener Nummernkreis, Pflichtvermerk „Gutschrift“ |
| Rechnungskorrektur (ändernde Rechnung statt vollständigem Storno) | ❌ | niedrig | M | Storno + neue Rechnung reicht rechtlich |
| Sammelrechnung (mehrere Leistungen/Lieferscheine eines Zeitraums) | ❌ | niedrig | M | |
| Prüfung der E-Rechnung gegen EN 16931 (Validierung, Prüfbericht) | 🟡 | mittel | M | eigene Regeln (z. B. Summenregeln) und Gegenlesen mit dem eigenen Parser; kein vollständiger Regelsatz-Prüfer |
| Rabatte je Position und auf die Gesamtsumme (prozentual/absolut) | ✅ | mittel | – | in Prozent, je Steuersatz gerundet, auch bei Bruttopreisen; PDF mit Zwischensumme, E-Rechnung mit Nachlässen (EN 16931); fester Betrag als negative Position; auch in Angeboten, Vorlagen und API |
| Positionen gruppieren (Zwischensummen) | ❌ | niedrig | M | |
| Abschlagsrechnungen und Schlussrechnung | ✅ | niedrig–mittel | L | Belegart je Rechnung, Abzug je Abschlag und Steuersatz, Aufstellung nach § 14 Abs. 5 UStG, E-Rechnung 326/380 ([Handbuch](abschlagsrechnungen.md)) |
| Rechnungen ins EU-Ausland und in Drittländer (Reverse Charge § 13b, innergemeinschaftliche Leistung, steuerfreie Ausfuhr) | ❌ | hoch, sobald solche Kunden da sind | M | Pflichthinweise, Steuerkategorien im XML, USt-IdNr. des Kunden prüfen |
| Rechnungen auf Englisch | ❌ | mittel | M | Texte der Vorlage übersetzen, Sprache je Kunde |
| Lieferschein aus Rechnung erzeugen | ❌ | niedrig | S | |
| Lohnkostenanteil ausweisen (§ 35a EStG, haushaltsnahe Dienstleistungen) | ❌ | niedrig | S | nur relevant bei Privatkunden im Handwerk |
| Anlagen mitschicken (z. B. AGB) | ❌ | niedrig | S | zusätzliche Datei im E-Mail-Versand |
| E-Mail-Versand mit CC/BCC und Vorlagen | ✅ | niedrig | – | Vorlagen je Dokumentart, Kopie an sich selbst, Cc und Bcc beim Versand von Rechnung, Angebot und Mahnung ([Handbuch](email.md#empfänger)) |
| Postausgang (Liste aller versendeten Dokumente) | ✅ | niedrig | – | Rechnungen, Mahnungen, Angebote mit Empfängern, Anhängen, Fehlversuchen; Filter und Suche ([Handbuch](email.md#postausgang)) |
| Kundenportal (Dokumente online abrufen) | ✅ | niedrig | – | geheime, widerrufbare Links je Kunde oder Dokument, optional befristet; `{link}` in E-Mails ([Handbuch](kundenportal.md)) |
| Kundenportal: Rechnung online bezahlen (Zahlungslink, GiroCode auf der Portalseite) | ✅ | niedrig | – | je offener Rechnung Bankverbindung, offener Betrag, Verwendungszweck und GiroCode; optional Zahlungslink aus einer Vorlage mit `{nummer}`, `{betrag}`, `{cent}`; Hinweise auf Skonto und Mahngebühren; Zahlung kommt über Bankabgleich bzw. Zahlungsdienst herein ([Handbuch](kundenportal.md#bezahlen)) |

## 2. Angebote

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Angebote erstellen, als PDF und per E-Mail | ✅ | mittel | – | eigener Nummernkreis, Entwurf → ausgestellt (unveränderlich, PDF/A), Kopie als neuer Entwurf |
| Gültigkeitsdauer des Angebots, Hinweis bei Ablauf | ✅ | niedrig | – | Standard aus den Einstellungen, „abgelaufen“ in Liste und Detail |
| Angebot in Rechnung umwandeln | ✅ | mittel | – | als Rechnungsentwurf, gegenseitige Verweise |
| Angebotsübersicht mit Status (offen/angenommen/abgelehnt) und CSV-Export | ✅ | niedrig | – | Reiter je Status, CSV mit Schutz vor Formel-Injection |
| Angebote in Auswertungen (Angebotsvolumen, Annahmequote) | ❌ | niedrig | S | |
| Abschlagsrechnungen aus einem Angebot | ✅ | niedrig | M | Abschlag in % des Angebots, Schlussrechnung aus dem Angebot zieht alle Abschläge ab |
| Angebot online annehmen bzw. elektronisch unterschreiben lassen | ➖ | niedrig | L | bräuchte eine öffentlich erreichbare Seite; widerspricht der abgeschotteten Installation |

## 3. Dokumentgestaltung

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Eigenes Logo | ✅ | mittel | – | Upload in den Einstellungen (PNG/JPEG/GIF, normalisiert, ohne Metadaten), oben links auf Rechnung, Angebot und Mahnung |
| Eigenes Briefpapier (Hintergrund-PDF, eigenes für Folgeseiten) | 🟡 | niedrig | S | als Bild (PNG/JPEG, A4) für erste und Folgeseiten ([Handbuch](gestaltung.md#briefpapier)); fehlt: PDF-Vorlage direkt übernehmen – bewusst nicht, weil fremde PDF-Seiten das PDF/A gefährden |
| Inhaltsblöcke ein-/ausschalten (z. B. Fußzeile, Bankdaten) | ✅ | niedrig | – | Briefkopf, Absenderzeile, Fußzeile, Bankdaten in der Fußzeile, GiroCode; Pflichtangaben bleiben immer (Steuernummer als Zeile, Name/Anschrift nicht vollständig abschaltbar) ([Handbuch](gestaltung.md)) |
| Mehrere Vorlagen je Dokumentart | 🟡 | niedrig | S | Textvorlagen (Betreff, Einleitung, Schlusstext) für Rechnungen und Angebote, im Entwurf wählbar ([Handbuch](gestaltung.md#textvorlagen)); fehlt: eigenes Briefpapier/eigene Schrift je Vorlage |
| Schriftauswahl / eigene Schriften | ✅ | niedrig | – | Go Sans, Go Mono oder eigene TrueType-Schrift (normal/fett), Prüfung auf Einbettungsrecht und nötige Zeichen ([Handbuch](gestaltung.md#schrift)) |
| Freies Layout per Stylesheet | ➖ | niedrig | XL | PDF wird direkt erzeugt, nicht aus HTML |
| Eigene Datenfelder an Kontakten/Projekten | 🟡 | niedrig | S | eigene Felder an Kunden und Lieferanten, Kundenfelder optional im Infoblock von Rechnung, Angebot und Mahnung (als Schnappschuss) ([Handbuch](gestaltung.md#eigene-felder)); fehlt: CSV-Import/-Export und API, eigene Felder an Projekten |

## 4. Mahnwesen und Zahlungseingang

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Übersicht offene Posten (inkl. überfällig) | ✅ | hoch | – | |
| Übersicht eingegangener Zahlungen | ✅ | mittel | – | über Bankumsätze und Status „bezahlt“ |
| Zahlungseingang zurücknehmen | ✅ | mittel | – | einzelne Zahlung oder alle; zugeordnete Bankbuchung wird wieder „neu“ |
| Teilzahlungen | ✅ | mittel | – | Zahlungsliste je Rechnung, anteilige Aufteilung Netto/USt in der EÜR, Bankabgleich (auch automatisch per Rechnungsnummer), API, Storno erstattet das Gezahlte |
| Restbetrag ausbuchen (Skonto, Forderungsausfall) mit USt-Korrektur (§ 17 UStG) | ✅ | mittel | – | Skonto und Forderungsausfall (Tabelle `invoice_deductions`, anteilig Netto/USt, keine Einnahme in der EÜR, zurücknehmbar, in der API) ([Handbuch](forderungsausfall.md)) |
| Zahlungserinnerung und 1.–3. Mahnung, direkt versenden | ✅ | hoch | – | Übersicht überfälliger Rechnungen mit nächstem Schritt, unveränderliches PDF, Gebühr je Stufe, Versand mit Rechnung im Anhang |
| Verzugszinsen und 40-€-Pauschale (§ 288 BGB) berechnen | ❌ | niedrig | S | Basiszinssatz müsste halbjährlich gepflegt werden |
| Mahngebühr beim Zahlungseingang automatisch als Einnahme verbuchen | ❌ | niedrig | S | derzeit Hinweis auf den Mehrbetrag, Gebühr von Hand als sonstige Einnahme erfassen |
| Mahntexte frei einstellbar | ✅ | mittel | – | je Stufe, mit Platzhaltern; E-Mail-Vorlage |
| Automatische Erinnerung bei Überfälligkeit (Zeitplan, wahlweise ohne Rückfrage versenden) | 🟡 | mittel | S | Vorschlag je Rechnung in der Übersicht nach einstellbarer Wartezeit ✅ ([Handbuch](mahnwesen.md)); automatisches Erstellen und Versenden ohne Rückfrage bewusst nicht umgesetzt |

## 5. Belege (Ausgaben und sonstige Einnahmen)

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Beliebig viele Belege mit Datei (PDF/Foto) | ✅ | hoch | – | mehrere Dateien auf einmal hochladbar |
| Beleg bar bezahlt oder per Überweisung, Zuordnung zur Bankbuchung | ✅ | hoch | – | |
| Ausgabenkategorien mit Erklärungen | ✅ | hoch | – | Positionen der Anlage EÜR plus eigene Kategorien |
| Einnahmenbelege | ✅ | mittel | – | |
| E-Rechnungen empfangen (XRechnung/ZUGFeRD) | ✅ | hoch | – | wird ausgelesen und lesbar angezeigt |
| Filterbare Belegübersicht, Suche | ✅ | mittel | – | Jahr, Kategorie, Status, Freitext |
| CSV-Export aller Belege | ✅ | mittel | – | |
| Anlagegüter erfassen | ✅ | hoch | – | Nutzungsdauer, Anschaffung, Abgang am Beleg; Abschreibungsplan je Beleg |
| Wiederkehrende Belege | 🟡 | niedrig | S | über Bankregeln und Lernen abgedeckt, kein eigener Zeitplan |
| Belege per E-Mail einsenden (eigener Posteingang) | ❌ | mittel | L | IMAP-Abruf eines Postfachs; Zugangsdaten nur über Umgebungsvariablen |
| Automatische Inhaltserkennung (Text aus PDF/Foto) | 🟡 | mittel | L | E-Rechnungen werden ausgelesen; für PDFs mit Textebene machbar, OCR für Fotos nur lokal (kein externer Dienst) |
| Belege an Kunden/Projekte weiterberechnen | ✅ | niedrig | M | Ausgabenbeleg als Position „Auslage …“ mit Aufschlag, am Beleg oder in der Projektabrechnung; gesperrt bis Entwurf gelöscht oder Rechnung storniert ([Handbuch](projekte.md#belege-weiterberechnen)) |
| Belege automatisch aus Online-Portalen abrufen (Lieferanten-Kundenkonten) | ➖ | niedrig | XL | je Portal eigene Anbindung; über Posteingang per E-Mail meist ausreichend |
| Volltextsuche im Belegarchiv (auch im Dateiinhalt) | ✅ | niedrig | M | FTS5-Index über Belegangaben und Text der PDF-/XML-Dateien, Wortanfänge, Fundstelle ([Handbuch](suche.md#volltextsuche-in-belegen)); fehlt: OCR für Fotos/Scans |
| Überweisung für offenen Beleg vorbereiten (QR-Code aus Beleg-IBAN oder SEPA-Datei) | ✅ | niedrig | – | GiroCode am offenen Beleg (IBAN aus E-Rechnung oder Lieferant, Zahlbetrag, Verwendungszweck); keine SEPA-Datei; Zahlungsauslösung über die Bank-Schnittstelle bewusst nicht (nur Lesezugriff) ([Handbuch](lieferanten.md#überweisen-per-qr-code)) |

## 6. Kasse

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Kassenbuch (Bareinnahmen/-ausgaben, laufender Bestand) | ❌ | niedrig–hoch | M | nur bei Bargeschäft nötig, dann aber GoBD-konform (unveränderlich, täglich) |

## 7. Kontakte

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Beliebig viele Kunden mit Kundennummer | ✅ | hoch | – | Suche, Archivierung, externe ID |
| Lieferanten als eigene Kontakte | ✅ | mittel | – | eigene Liste mit Nummer, Anschrift, USt-IdNr., IBAN; Belege werden über den Namen automatisch zugeordnet (neuer Name = neuer Lieferant), Zusammenführen mit gemerkter Schreibweise, Ausgaben je Jahr ([Handbuch](lieferanten.md)) |
| Gruppen/Farben für Kontakte | ❌ | niedrig | S | |
| Mehrere Ansprechpartner je Kontakt | ✅ | niedrig | S | Name, Funktion, E-Mail, Telefon; Cc-Vorbelegung beim Versand, Suche ([Handbuch](ansprechpartner.md)); fehlt: im CSV-Import/-Export und in der API |
| Bild am Kontakt | ❌ | niedrig | XS | |
| Bankdaten und SEPA-Lastschriftmandat am Kontakt | ❌ | niedrig–mittel | M | Mandat sinnvoll erst mit Lastschrift-Datei (pain.008) |
| CSV-Export der Kontakte | ✅ | niedrig | – | Kunden und Lieferanten, wieder einlesbar ([Handbuch](kontakte-csv.md)) |
| Import von Kunden/Lieferanten per CSV | ✅ | mittel | – | Spalten am Namen erkannt, UTF-8/Windows-1252, Dubletten übersprungen, alles oder nichts ([Handbuch](kontakte-csv.md)) |

## 8. Projekte und Zeiterfassung

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Projekte mit Status, Budget, Dokument- und Finanzübersicht | ✅ | niedrig–mittel | L | Status aktiv/pausiert/abgeschlossen, Budget in € und Stunden, Rechnungen/Angebote/Belege zuordnen (auch nachträglich, nicht auf dem Dokument), Umsatz, Kosten, Ergebnis ([Handbuch](projekte.md)) |
| Aufgaben je Projekt | ✅ | niedrig | M | Liste zum Abhaken, Zeit je Aufgabe |
| Zeiterfassung im Browser (Stoppuhr, nachtragen, Kommentar) | ✅ | niedrig–mittel | M | eine Stoppuhr, Nachtragen mit 1:30 / 1,5 / 90 min, abrechenbar ja/nein |
| Zeiten direkt abrechnen (Zeiten → Rechnungspositionen) | ✅ | mittel, falls nach Stunden abgerechnet wird | S | Abrechnungstakt, Positionen je Eintrag/Aufgabe/gesamt, Einträge gesperrt; frei nach Löschen des Entwurfs oder Storno |
| Wochenbericht Zeiten | ✅ | niedrig | S | ISO-Kalenderwoche, Projekte × Tage |
| Zeiten als CSV exportieren | ✅ | niedrig | S | Woche, Zeitraum oder Projekt ([Handbuch](projekte.md#csv-export)) |
| Monats-/Jahresbericht Zeiten (Summen je Projekt und Monat) | ✅ | niedrig | S | Projekte × Monate, Monat mit abgerechnet/offen ([Handbuch](projekte.md#monats--und-jahresbericht)) |
| Projekte und Zeiten in Schnellsuche und API | ✅ | niedrig | S | Suche über Name, Kunde, Beschreibung, Aufgaben; API: Projekte lesen/anlegen, Zeiten lesen/erfassen mit `external_ref` ([API](api.md#projekte-und-zeiten)) |
| Stundennachweis als Anlage zur Rechnung (PDF) | ✅ | niedrig | M | beim Festschreiben als PDF/A gespeichert (unveränderlich), im E-Mail-Anhang und im Kundenportal ([Handbuch](projekte.md#stundennachweis)) |
| Zeiten per API ändern/löschen, Aufgaben per API | ❌ | niedrig | S | bisher nur anlegen und lesen |
| Zusammenarbeit im Team, Zeiten je Mitarbeiter | ➖ | niedrig | L | Zielgruppe: ein Benutzer |

## 9. Bank

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Automatischer Kontoabruf (PSD2) | ✅ | hoch | – | alle 8 h und auf Knopfdruck |
| Import von Umsatzdateien | ✅ | hoch | – | CSV und CAMT.053; MT940 fehlt (veraltet, XS–S) |
| Mehrere Konten | 🟡 | mittel | S | mehrere Verbindungen möglich; Umsätze, Salden und Filter nicht je Konto getrennt |
| Zahlungen mit Rechnungen und Belegen abgleichen | ✅ | hoch | – | automatisch und manuell, ohne Doppelungen |
| Dokument aus Buchung anlegen | ✅ | hoch | – | Rechnung oder Beleg |
| Regeln / Gegenkonten festlegen | ✅ | mittel | – | Regeln plus lernende Zuordnung für Abbuchungen und sonstige Einnahmen (Vorschlag in der Bankliste, eindeutige automatisch; Eingänge nicht, wenn eine offene Rechnung genau den Betrag erwartet) ([Handbuch](bank.md#automatischer-abgleich)) |
| Rechnung aus Zahlungseingang (Dauerauftrag, Vorkasse) | ✅ | mittel | – | Bankregel erzeugt bezahlte Rechnung (Entwurf mit vorbelegtem Rechnungsdatum oder sofort festgeschrieben); Leistungszeitraum Buchungstag oder Kalendermonat; sofort festschreiben und per E-Mail versenden ([Handbuch](bank.md#regeln-für-zahlungseingänge)) |
| Ausbleibende regelmäßige Zahlung erkennen (z. B. gekündigter Dauerauftrag) | ✅ | mittel | – | Rhythmus und Toleranz je Bankregel, Hinweis in der Übersicht ([Handbuch](bank.md#regeln-für-zahlungseingänge)) |
| Suche und Filter in Bankumsätzen | ✅ | mittel | – | Suche (Name, IBAN, Zweck, Notiz, Betrag), Jahr, Zeitraum, Richtung, Stand; Summen und Saldo aller Treffer; Filter und Scrollposition bleiben nach Aktionen erhalten (ohne Neuladen) ([Handbuch](bank.md#liste-suche-und-export)) |
| Kontostand und Kontoauszug je Zeitraum | ❌ | niedrig | M | Saldo nur bei PSD2 bzw. CAMT verfügbar |
| Online-Zahlungsdienste als Konto (z. B. Karten-/Wallet-Umsätze) | 🟡 | mittel | M | ein Zahlungsdienst angebunden (Zahlungen, Gebühren, Erstattungen, Auszahlungen und Einzüge eines negativen Guthabens als Geldtransit, automatisch oder von Hand zugeordnet; früheres *Übernehmen ab* wird nachgeholt); fehlt: weitere Dienste |
| Rechnung sofort nach Online-Zahlung erstellen und versenden | ✅ | mittel | – | Webhook mit Signaturprüfung stößt den Abruf an; Rechnung wird festgeschrieben und auf Wunsch per E-Mail verschickt |
| Steuerrücklage: empfohlenen Betrag für Umsatz- und Einkommensteuer laufend anzeigen | 🟡 | mittel | S | Einkommensteuer, Soli, Kirchensteuer ✅ (anteilig bis heute, abzüglich Vorauszahlungen, [Handbuch](steuerschaetzung.md)); es fehlt die USt-Zahllast (kommt mit den UStVA-Kennzahlen); Umbuchung auf Unterkonto ➖ |
| Eigenes Geschäftskonto, Karte, Unterkonten | ➖ | – | – | Banksache; Billbird liest nur Umsätze |

## 10. Steuern und Auswertungen

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Kleinunternehmerregelung schaltbar | ✅ | hoch | – | inkl. Grenze mit Hochrechnung (Gesamtumsatz ohne Umsatzsteuer) |
| Kleinunternehmer-Status je Zeitraum (Wechsel zum Jahreswechsel bzw. bei Überschreiten der Grenze im Jahr) | ✅ | hoch | – | Wechsel mit „gilt ab“ in den Einstellungen (auch nachträglich oder vorgemerkt), Zeiträume als Tabelle, letzter Wechsel löschbar; EÜR, Anlageverzeichnis, Auswertungen und Projektkosten je Vorgang (Rechnung nach Kennzeichen, Beleg nach Datum, Anlagegut nach Anschaffung); gemischtes Jahr mit getrennten Erlöszeilen; Warnung, wenn Rechnungen nicht zu den Zeiträumen passen ([Handbuch](rechtliches.md#kleinunternehmer--19-ustg)) |
| Ist-Versteuerung | ✅ | hoch | – | Auswertungen nach Zahlungsdatum |
| EÜR (Anlage EÜR) | ✅ | hoch | – | Finanzamt-Ansicht und ausführlich, CSV, Prüfliste (auch: offene Rechnungen, Rechnungen, die nicht zu den Kleinunternehmer-Zeiträumen passen) |
| 10-Tage-Regel für regelmäßige Zahlungen um den Jahreswechsel | ✅ | mittel | – | Hinweis in der Prüfliste mit dem tatsächlich verschobenen Betrag (ohne Ausbuchungen), Zuordnung zum Jahr |
| Laufende Schätzung der Steuerlast (Einkommensteuer auf den bisherigen Gewinn) | ✅ | mittel | – | Hochrechnung aufs Jahr, Tarif § 32a EStG 2025/2026 (Splitting), Soli mit Milderungszone, Kirchensteuer vereinfacht; eigene Angaben je Jahr; als Orientierung gekennzeichnet. Tarif jedes Jahr nach Verkündung nachtragen ([Handbuch](steuerschaetzung.md)) |
| Vorbereitung der Einkommensteuererklärung (Zahlen für die Anlagen zusammenstellen) | ❌ | niedrig | M | EÜR-Werte sind die Hauptsache; Rest liegt außerhalb der Firmenbuchhaltung |
| Übergabe der EÜR an ein Steuererklärungsprogramm (Datei) | ❌ | niedrig | M | CSV vorhanden; kein Standardformat dafür |
| AfA-Verzeichnis (Anlageverzeichnis mit Abschreibung) | ✅ | hoch | – | linear monatsgenau, Sammelposten, Restbuchwert bei Abgang; AfA in der EÜR, CSV; Hinweise zum einheitlichen Wahlrecht GWG/Sammelposten |
| Degressive AfA und Sonderabschreibung (§ 7 Abs. 2, § 7g EStG) | ❌ | niedrig–mittel | M | degressiv nur für Anschaffungen 07/2025–12/2027; Investitionsabzugsbetrag fehlt ebenfalls |
| Umsatzsteuer-Voranmeldung (Kennzahlen monatlich/vierteljährlich) | ❌ | hoch, ohne Kleinunternehmerregelung | M | Kennzahlen berechnen und anzeigen; Übermittlung selbst über das Steuerportal |
| Umsatzsteuer-Jahresübersicht | ❌ | mittel | S | baut auf UStVA auf |
| Zusammenfassende Meldung (EU-Leistungen) | ❌ | niedrig–mittel | S | nur mit EU-Kunden, nach Reverse Charge |
| Export für die Steuerberatung (Buchungsstapel im üblichen Format, SKR03/04) | ❌ | mittel–hoch | L | Kontenzuordnung je Kategorie, Belegbilder mitgeben; zusätzlich Auswertungen als PDF/Tabelle |
| Kontenrahmen SKR03/SKR04 wählbar | ❌ | mittel | M | Voraussetzung für den Export |
| Elektronische Übermittlung ans Finanzamt (ELSTER) | ❌ | niedrig | XL | Zertifikat, Schnittstelle; manuelle Übertragung der Kennzahlen reicht zunächst |
| Betriebswirtschaftliche Auswertung (Monat, Quartal, Vorjahr, kumuliert) | 🟡 | mittel | S | Auswertungen mit Vorjahresvergleich und Diagrammen vorhanden; keine klassische BWA-Gliederung, kein PDF-Export |
| Liquidität / Cashflow | 🟡 | mittel | M | erwartete Eingänge und laufende Kosten vorhanden; keine Vorschau des Kontostands |
| Frei wählbare Berichtszeiträume | ✅ | mittel | – | |
| Zugang für die Steuerberatung (nur lesen) | ✅ | mittel | – | Rolle „lesen“ über die Kommandozeile; zentrale Rechteprüfung auf allen Routen, Datensicherung gesperrt ([Handbuch](lesezugang.md)) |
| Benutzerverwaltung in der Oberfläche (anlegen, Rolle ändern, sperren) | ❌ | niedrig | S | bisher nur per Kommandozeile |

## 11. Import, Export, Schnittstellen

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| CSV-Export aller wichtigen Daten | ✅ | mittel | – | Rechnungen, Belege, EÜR, Bankumsätze (mit Filter), Kunden, Lieferanten und Artikel |
| Komplettsicherung und Wiederherstellung | ✅ | hoch | – | eine Datei, auch per Kommandozeile |
| REST-API | 🟡 | mittel | – | Rechnungen anlegen/abrufen/bezahlt melden; Projekte lesen/anlegen, Zeiten lesen/erfassen; Kunden, Belege, Rechnungslisten fehlen |
| Import von Artikeln, Kontakten, Rechnungen per CSV | 🟡 | mittel | M | Kunden, Lieferanten und Artikel ✅ ([Handbuch](artikel.md#csv-export-und--import)); alte Rechnungen fehlen |
| Datenexport nach GoBD für Betriebsprüfung (Beschreibungsstandard, index.xml) | ✅ | mittel | – | ZIP je Jahr mit Rechnungen, Positionen, Zahlungen, Abzügen, Belegen, Bankumsätzen, Stammdaten; index.xml gegen die DTD getestet ([Handbuch](betriebspruefung.md)) |
| E-Rechnungen automatisch aus einem E-Mail-Postfach übernehmen | ❌ | mittel | L | wie Beleg-Posteingang; XML wird schon ausgelesen |

## 12. Allgemein

| Funktion | Stand | Wichtigkeit | Aufwand | Notiz |
|---|---|---|---|---|
| Startseite mit Übersicht | ✅ | hoch | – | Hinweise, Kennzahlen (Einnahmen nach Zahlungsdatum wie EÜR), Verlauf 12 Monate ([Handbuch](hinweise.md#kennzahlen)) |
| Übersichtliche Einstellungen | ✅ | mittel | – | Reiter (Firma, Steuer, Bankverbindung, Rechnungen, E-Mail, Angebote, Mahnwesen, Buchhaltung), Speicherleiste immer sichtbar mit Hinweis auf ungespeicherte Änderungen; nach dem Speichern bleibt der Reiter offen; ohne JavaScript alle Abschnitte untereinander ([Handbuch](installation.md#einstellungen)) |
| Artikel/Leistungen mit Preisen (Stammdaten) | ✅ | mittel | – | Nummer, Text, Einheit, Preis netto/brutto, Steuersatz, Archiv; Einfügen in Rechnung, Angebot und Vorlage mit Umrechnung der Preisart |
| Umsatz je Artikel auswerten | ❌ | niedrig | S | Positionen merken sich bisher nicht, aus welchem Artikel sie stammen |
| Schnellsuche über alle Inhalte | ✅ | mittel | – | Kunden, Lieferanten, Rechnungen, Angebote, Belege, Bankumsätze, Artikel, Projekte; auch nach Betrag und IBAN; eindeutige Nummer öffnet direkt; Taste / ([Handbuch](suche.md)) |
| Hinweise und Benachrichtigungen (z. B. Freigabe läuft ab, überfällige Rechnungen) | 🟡 | mittel | S | zentrale Liste in der Übersicht mit Zahl im Menü, verschwindet bei Erledigung, inkl. nicht automatisch versendeter Rechnungen ([Handbuch](hinweise.md)); es fehlt eine Benachrichtigung per E-Mail |
| GoBD: Unveränderbarkeit, lückenlose Nummern, Protokoll | ✅ | hoch | – | |
| Verfahrensdokumentation (GoBD) | ✅ | hoch | – | aus eigenen Angaben erzeugt, jede Fassung unveränderlich mit PDF |
| Mehrere Firmen (Mandanten) in einer Installation | ➖ | niedrig | L | einfacher: je Firma ein eigener Container mit eigener Datenbank |
| Fuzz-Tests für Parser und Rechnungssummen | ✅ | mittel | – | `money` (Zahlen lesen, Summen netto/brutto, Storno), Bank-Import (CSV/CAMT), Textauszug aus PDF/XML; fand ungeprüfte CAMT-Datumsangaben ([Entwicklung](entwicklung.md#tests)) |
| Fuzz-Tests für weitere Eingaben von außen | ❌ | niedrig | S | Kontakt- und Artikel-CSV, PSD2-Antworten, Stripe-Webhook-Signatur, EPC-QR-Code, E-Rechnung lesen |
| Handbuch (Installation, Konfiguration, Anbindungen, API, Rechtliches) | ✅ | hoch | – | `docs/`, Vollständigkeit der Umgebungsvariablen und Links per Test geprüft |
| Einrichtung auf einem Server mit Subdomain und HTTPS | ✅ | hoch | – | Schritt-für-Schritt-Anleitung; Caddy mit automatischem Let's-Encrypt-Zertifikat als optionale Compose-Datei, Beispiele für nginx und Apache ([Handbuch](einrichtung.md)) |
| Handbuchseite für wiederkehrende Rechnungen | ❌ | mittel | XS | Funktion vorhanden, bisher nur in README und E-Mail-Kapitel beschrieben |
| Veröffentlichung als Open Source | 🟡 | hoch | XS | Lizenz AGPL-3.0 (`LICENSE`), Repository auf GitHub (noch privat); `SECURITY.md`, `CONTRIBUTING.md`, Vorlagen für Issues und Pull Requests ([Entwicklung](entwicklung.md#pipeline-und-github)); es fehlen Screenshots in der README und das Umschalten auf öffentlich |
| Pipeline auf GitHub (Tests, Schwachstellen, Docker-Build, Updates) | ✅ | hoch | – | gofmt, go vet, Tests mit Race-Detektor, govulncheck (auch wöchentlich), Docker-Build; Dependabot für Go, Docker und Actions ([Entwicklung](entwicklung.md#pipeline-und-github)) |
| Fertiges Docker-Image (GHCR) und Releases mit Versionsnummer | ✅ | mittel | – | ab 0.1.0: Image für amd64/arm64 mit SBOM und Herkunftsnachweis, GitHub-Release aus `CHANGELOG.md`, Version unter Konto, `billbird version` und in der Verfahrensdokumentation ([Installation](installation.md#versionen), [Entwicklung](entwicklung.md#releases)) |
| Hilfetexte zu steuerlichen Fragen direkt an der Stelle | 🟡 | mittel | S | Erklärungen bei Kategorien und Kleinunternehmergrenze; ausbaufähig, immer als Hilfe statt Beratung |
| Mehrere Benutzer | 🟡 | niedrig | M | mehrere Konten mit den Rollen „voll“ und „lesen“ ([Lesezugang](lesezugang.md)); keine feineren Rechte, Verwaltung nur per Kommandozeile |
| Zwei-Faktor-Anmeldung, Sperre nach Fehlversuchen | ✅ | hoch | – | |
| Bedienung auf Smartphone und Tablet | ✅ | mittel | M | alle Seiten im Browser: Menü-Knopf, Positionen und Bankumsätze als Karten, Touch-Größen, Kamera für Belege ([Handbuch](mobil.md)) |
| App für Smartphones | ➖ | niedrig | XL | nicht nötig: die Weboberfläche ist vollständig mobil bedienbar ([Handbuch](mobil.md)); offline und Push-Mitteilungen gibt es nicht |
| Kein Fremd-Logo auf Dokumenten, eigene Daten, kein Hosting-Zwang | ✅ | – | – | selbst gehostet |

---

## Empfohlene Reihenfolge

Gewichtet nach Nutzen und rechtlicher Notwendigkeit im Verhältnis zum Aufwand:

| # | Paket | Aufwand | Warum |
|---|---|---|---|
| 1 | **Export für die Steuerberatung** (Buchungsstapel mit SKR03/04) | L | lohnt sich, sobald eine Steuerberatung beteiligt ist |
| 2 | **Englische Rechnungen** | M | bei ausländischen Kunden |
| 3 | **Beleg-Posteingang per E-Mail**, Texterkennung aus PDFs | L | spart Arbeit, aber nicht dringend |
| 4 | **Kassenbuch** | M | nur bei Bargeschäft |

**Zurückgestellt** – der Schwerpunkt liegt vorerst auf Kleinunternehmern (§ 19 UStG) mit Kunden im Inland; wieder
aufnehmen, sobald der jeweilige Anlass eintritt:

| Paket | Aufwand | Wieder aufnehmen, wenn … |
|---|---|---|
| **Einkommensteuertarif 2027** in der Steuerschätzung nachtragen | XS | der Tarif 2027 verkündet ist (bis dahin schätzt Billbird 2027 mit dem Tarif 2026) |
| **UStVA-Kennzahlen** und USt-Jahresübersicht | M | Billbird für Firmen ohne Kleinunternehmerregelung ausgebaut wird |
| **Auslandsrechnungen** (Reverse Charge, EU, Drittland) und ggf. ZM | M | Kunden im Ausland hinzukommen (sonst rechtlich falsche Rechnungen möglich) |

Die steuerlichen Einschätzungen in dieser Übersicht sind eine Planungshilfe, keine Steuerberatung.
