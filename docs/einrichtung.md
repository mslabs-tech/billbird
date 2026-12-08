# Einrichtung auf einem Server (Subdomain mit HTTPS)

Diese Anleitung bringt Billbird Schritt für Schritt auf einen eigenen Server, erreichbar unter einer Subdomain einer
Domain, die du schon hast – z. B. `billbird.example.de` – mit HTTPS-Zertifikat von Let's Encrypt. Die Hauptdomain
und deine Website bleiben davon unberührt, auch wenn sie bei einem anderen Anbieter liegen.

```
Browser ──HTTPS──▶ billbird.example.de:443 ──▶ Reverse Proxy (Zertifikat) ──▶ Billbird (127.0.0.1:8080, Docker)
```

Billbird selbst spricht nur HTTP und lauscht nur lokal; Verschlüsselung und Zertifikat übernimmt ein Reverse Proxy
davor. Ohne HTTPS ist keine Anmeldung möglich (die Cookies sind `Secure`).

**Du brauchst:**

- einen Linux-Server (z. B. ein kleiner VPS mit Debian oder Ubuntu) mit öffentlicher IP-Adresse; 1 CPU und 1 GB RAM
  reichen (Billbird selbst braucht etwa 20–50 MB),
- Zugriff auf die DNS-Einstellungen deiner Domain (beim Domain-Anbieter bzw. Hoster),
- etwa 30 Minuten.

In den Beispielen steht `billbird.example.de` für deine Subdomain und `203.0.113.10` für die IP-Adresse des Servers.

## 1. Subdomain im DNS anlegen

In der DNS-Verwaltung deiner Domain einen Eintrag für die Subdomain anlegen:

| Typ | Name | Wert |
|---|---|---|
| `A` | `billbird` | IPv4-Adresse des Servers, z. B. `203.0.113.10` |
| `AAAA` | `billbird` | IPv6-Adresse des Servers – **nur**, wenn der Server per IPv6 erreichbar ist |

Den Eintrag legst du dort an, wo die DNS-Einträge der Domain verwaltet werden – das muss nicht der Server deiner
Website sein. Andere Einträge (Website, E-Mail) bleiben unverändert. Gibt es für die Domain einen `CAA`-Eintrag, muss
er `letsencrypt.org` erlauben.

Prüfen (kann je nach Anbieter einige Minuten bis Stunden dauern):

```bash
dig +short billbird.example.de A      # muss die IP des Servers zeigen
dig +short billbird.example.de AAAA   # leer oder die IPv6 des Servers – nie eine fremde Adresse
```

## 2. Server vorbereiten

Docker und Docker Compose installieren, am einfachsten nach der offiziellen Anleitung
(<https://docs.docker.com/engine/install/>). Danach prüfen:

```bash
docker --version && docker compose version
```

Firewall: nur SSH, HTTP und HTTPS öffnen. Port 80 wird für die Ausstellung des Zertifikats gebraucht und leitet
danach auf HTTPS um.

```bash
sudo ufw allow OpenSSH
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
sudo ufw enable
```

Port 8080 **nicht** öffnen. Billbird ist in `docker-compose.yml` bewusst nur an `127.0.0.1` gebunden – wichtig, weil
Docker veröffentlichte Ports an der `ufw`-Firewall vorbei freigibt.

## 3. Billbird holen und konfigurieren

```bash
sudo git clone https://github.com/mslabs-tech/billbird.git /opt/billbird
sudo chown -R "$USER" /opt/billbird && cd /opt/billbird
cp .env.example .env
chmod 600 .env
nano .env
```

In der `.env` mindestens eintragen:

```bash
ERP_BASE_URL=https://billbird.example.de
BILLBIRD_DOMAIN=billbird.example.de      # nur für Variante A
```

`ERP_BASE_URL` braucht Billbird für Links nach außen (Bankfreigabe, Stripe-Webhook, `{link}` in E-Mails). Den
Mailserver kannst du gleich mit eintragen oder später ergänzen ([E-Mail-Versand](email.md)); alle Variablen stehen
unter [Konfiguration](konfiguration.md). Die `.env` enthält Zugangsdaten und gehört nicht ins Git-Repository.

## 4. Starten mit HTTPS

Welche Variante passt?

- **A – Ports 80 und 443 sind frei** (auf dem Server läuft noch kein Webserver): Billbird bringt Caddy mit, der das
  Zertifikat selbst holt und erneuert. Das ist der einfachste Weg.
- **B – auf dem Server läuft schon ein Webserver** (z. B. nginx, Apache oder Caddy für die Website): Billbird als
  weitere Seite dort eintragen.

Prüfen, ob die Ports belegt sind: `sudo ss -tlnp | grep -E ':(80|443) '` – keine Ausgabe heißt: frei.

### Variante A: mitgelieferter Caddy

```bash
docker compose -f docker-compose.yml -f docker-compose.caddy.yml up -d --build
docker compose -f docker-compose.yml -f docker-compose.caddy.yml logs -f caddy   # warten auf „certificate obtained successfully“, dann Strg+C
```

Damit du die beiden `-f` nicht bei jedem Befehl angeben musst, kannst du sie einmal in die `.env` schreiben:

```bash
echo 'COMPOSE_FILE=docker-compose.yml:docker-compose.caddy.yml' >> .env
```

Danach genügt überall `docker compose …` (auch bei Updates und in den anderen Kapiteln des Handbuchs).

Die Konfiguration steht in `deploy/Caddyfile`. Zertifikate liegen im Volume `caddy-data` und werden automatisch
erneuert; HTTP wird auf HTTPS umgeleitet.

### Variante B: vorhandener Webserver

Billbird ohne Caddy starten:

```bash
docker compose up -d --build
curl -s http://127.0.0.1:8080/healthz     # muss „ok“ liefern
```

Dann im vorhandenen Webserver eine Seite für die Subdomain anlegen. Wichtig in jedem Fall: den `Host`-Header
unverändert weitergeben (Billbird prüft damit die Herkunft von Formularen) und `X-Forwarded-For` setzen (echte
IP-Adresse für die Sperre nach Fehlversuchen und das Protokoll).

**nginx** mit certbot – Datei `/etc/nginx/sites-available/billbird`:

```nginx
server {
    listen 80;
    listen [::]:80;
    server_name billbird.example.de;

    client_max_body_size 20m;          # Belege; zum Einspielen großer Backups höher setzen
    proxy_read_timeout 300s;           # große Backups herunterladen

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

```bash
sudo ln -s /etc/nginx/sites-available/billbird /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
sudo certbot --nginx -d billbird.example.de --redirect   # holt das Zertifikat, ergänzt HTTPS und die Umleitung
```

certbot richtet die automatische Erneuerung selbst ein (`sudo certbot renew --dry-run` prüft sie).

**Caddy** (auf dem Server installiert) – in der vorhandenen `Caddyfile` ergänzen und `sudo systemctl reload caddy`:

```
billbird.example.de {
    reverse_proxy 127.0.0.1:8080
}
```

**Apache** mit certbot – Module aktivieren (`sudo a2enmod proxy proxy_http headers`) und
`/etc/apache2/sites-available/billbird.conf` anlegen:

```apache
<VirtualHost *:80>
    ServerName billbird.example.de
    ProxyPreserveHost On
    ProxyPass / http://127.0.0.1:8080/
    ProxyPassReverse / http://127.0.0.1:8080/
</VirtualHost>
```

```bash
sudo a2ensite billbird && sudo systemctl reload apache2
sudo certbot --apache -d billbird.example.de --redirect
```

Apache setzt `X-Forwarded-For` beim Weiterleiten selbst.

Andere Proxys (Traefik, ein Proxy-Manager, ein Proxy auf einem anderen Rechner) funktionieren genauso: HTTPS
terminieren, an Port 8080 weiterleiten, `Host` erhalten, `X-Forwarded-For` setzen. Läuft der Proxy auf einem anderen
Rechner, die Portbindung in `docker-compose.yml` entsprechend anpassen und den Port per Firewall nur für den Proxy
freigeben.

## 5. Prüfen

```bash
curl -sI http://billbird.example.de | head -3    # Umleitung (301 oder 308) auf https://
curl -sI https://billbird.example.de/login | grep -i -E '^HTTP|strict-transport'   # 200 und Strict-Transport-Security
```

Im Browser `https://billbird.example.de` öffnen: Schloss-Symbol ohne Warnung, Anmeldeseite erscheint.

## 6. Ersten Benutzer anlegen und einrichten

```bash
docker compose exec billbird billbird user add admin   # Passwort wird abgefragt (mindestens 12 Zeichen)
```

Dann anmelden und weiter mit den [ersten Schritten](installation.md#erste-schritte): Zwei-Faktor-Anmeldung, Firmendaten,
E-Mail, Datensicherung.

## 7. Datensicherung nicht vergessen

Die Datenbank liegt im Docker-Volume `erp-data`. Eine regelmäßige Sicherung **außerhalb des Servers** ist Pflicht
(Aufbewahrung bis zu 10 Jahre) – siehe [Datensicherung](datensicherung.md), dort auch ein Beispiel für einen
nächtlichen Cronjob.

## Zugriff einschränken (empfohlen)

Billbird ist mit Passwort, Zwei-Faktor-Anmeldung und Sperre nach Fehlversuchen gesichert. Noch sicherer ist es, die
Oberfläche nur aus dem eigenen Netz oder VPN erreichbar zu machen. Von außen erreichbar bleiben müssen dann nur die
Pfade, die andere aufrufen:

| Pfad | wer ruft auf | nötig wenn |
|---|---|---|
| `/p/` | deine Kunden | [Kundenportal](kundenportal.md) genutzt wird |
| `/stripe/webhook` | Stripe | [Stripe](stripe.md)-Webhook eingerichtet |
| `/api/` | dein Shop bzw. andere Programme | [API](api.md) genutzt wird (eigener Token-Schutz) |
| `/bank/connect/callback` | dein Browser nach der Freigabe bei der Bank | Kontoabruf; der Browser ist ohnehin deiner |
| `/static/` | Browser auf der Portalseite | Kundenportal genutzt wird (Schriften, Stylesheet) |

### Beispiel: alles außer Webhook und Portal nur aus dem eigenen Netz

Caddy (`deploy/Caddyfile` bzw. eigene Caddyfile):

```
billbird.example.de {
    @public path /stripe/webhook /p/* /static/*
    handle @public {
        reverse_proxy billbird:8080        # Variante B: 127.0.0.1:8080
    }
    handle {
        @extern not remote_ip 192.168.0.0/16 10.0.0.0/8
        respond @extern 403
        reverse_proxy billbird:8080
    }
}
```

nginx:

```nginx
location = /stripe/webhook { proxy_pass http://127.0.0.1:8080; proxy_set_header Host $host; proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for; }
location /p/               { proxy_pass http://127.0.0.1:8080; proxy_set_header Host $host; proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for; }
location /static/          { proxy_pass http://127.0.0.1:8080; proxy_set_header Host $host; }
location / {
    allow 192.168.0.0/16;
    deny all;
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
}
```

Die Netze an dein eigenes Netz bzw. VPN anpassen. Bei Variante A vorher prüfen, dass Caddy die echten Absender sieht
(`docker compose logs billbird` zeigt die IP-Adressen): Je nach Docker-Einstellung erscheint bei IPv6-Zugriffen
sonst die Adresse des Docker-Netzes, und die Sperre greift nicht oder für alle.

## Fehlersuche

| Problem | Ursache und Lösung |
|---|---|
| Zertifikat wird nicht ausgestellt („challenge failed“, „timeout“) | DNS zeigt noch nicht auf den Server (`dig` prüfen), Port 80 in der Firewall oder beim Hoster gesperrt, oder ein falscher `AAAA`-Eintrag. Nach mehreren Fehlversuchen sperrt Let's Encrypt zeitweise – erst die Ursache beheben, dann neu starten. |
| Browser warnt vor dem Zertifikat | Zertifikat noch nicht ausgestellt (Logs des Proxys ansehen) oder falscher Name in `BILLBIRD_DOMAIN` bzw. `server_name`. |
| Anmeldung scheint zu klappen, man landet aber wieder auf der Anmeldeseite | Billbird wird über `http://` aufgerufen; Cookies gibt es nur über HTTPS. Immer `https://` verwenden, Umleitung im Proxy einrichten. |
| „Anfrage von fremder Herkunft abgelehnt“ beim Absenden von Formularen | Der Proxy verändert den `Host`-Header (nginx: `proxy_set_header Host $host;`, Apache: `ProxyPreserveHost On`), oder die Seite wurde unter einer anderen Adresse geöffnet als der, an die das Formular geht. |
| 502 / „Bad Gateway“ | Billbird läuft nicht: `docker compose ps`, `docker compose logs billbird`. |
| 413 beim Hochladen | Upload-Grenze des Proxys zu klein (nginx: `client_max_body_size`). |
| Im Protokoll steht immer dieselbe IP-Adresse | Der Proxy setzt `X-Forwarded-For` nicht, oder `ERP_TRUST_PROXY` fehlt (in `docker-compose.yml` voreingestellt). |
| Port 80/443 „already in use“ beim Start von Variante A | Auf dem Server läuft schon ein Webserver – Variante B verwenden. |
