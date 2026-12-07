# HTTPS komunikacija Users servisa

Ovaj dokument opisuje demonstraciju zadataka T-39 do T-44: Users servis radi
preko HTTPS-a, a API Gateway i Files servis proveravaju njegov sertifikat pri
internoj komunikaciji.

## Arhitektura

```text
Frontend -- HTTPS --> API Gateway -- HTTPS --> Users servis
                                      ^
Files servis ---------------- HTTPS --|
```

Gateway je javna ulazna tacka na portu `8080`. Users servis nema objavljen
host port; dostupan je samo servisima u Docker mrezi na
`https://users-service:8443`.

## Sertifikati i konfiguracija

Promenljive iz `.env` / `.env.example`:

```env
USERS_TLS_ENABLED=true
USERS_TLS_CERT_FILE=/certs/users.crt
USERS_TLS_KEY_FILE=/certs/users.key
USERS_TLS_CA_FILE=/certs/users/users.crt
```

Pri prvom lokalnom pokretanju Users servis napravi samopotpisan sertifikat sa
imenom `users-service` i cuva ga u Docker volume-u `users_certs`. Taj volume
se montira samo za citanje u Files i Gateway kontejnere. Oni koriste sertifikat
kao poverljivi CA fajl i ne koriste `InsecureSkipVerify`.

Za produkciju se sertifikat i privatni kljuc montiraju spolja na iste putanje.
Kod ne generise sertifikat ako oba fajla vec postoje.

## Pokretanje

```powershell
Copy-Item .env.example .env
docker compose up --build
```

Samopotpisani sertifikat znaci da browser pri prvom otvaranju gateway-a moze
traziti lokalno prihvatanje sertifikata. To je ocekivano samo za razvojno
okruzenje.

## Provere za demonstraciju

1. Proveri HTTPS gateway:

   ```powershell
   curl.exe -k https://localhost:8080/health
   ```

2. Proveri da je Users servis zdrav iz Docker mreze:

   ```powershell
   docker compose exec files-service wget --ca-certificate=/certs/users/users.crt -qO- https://users-service:8443/health
   ```

3. Registruj i potvrdi korisnika, prijavi se i pozovi kvotu kroz gateway:

   ```text
   GET https://localhost:8080/api/users/users/me/quota
   Authorization: Bearer <JWT>
   ```

4. Otpremi datoteku. Files servis pre upisa sinhrono cita kvotu preko HTTPS-a,
   a posle uspesnog upisa salje HTTPS promenu `used_storage` Users servisu.

5. Za test otkaza privremeno zaustavi Users servis:

   ```powershell
   docker compose stop users-service
   ```

   Gateway treba da vrati `502 Bad Gateway` za zahtev koji mora da stigne do
   Users servisa, a Files servis treba da tretira proveru kvote kao nedostupnu
   umesto da dopusti otpremanje bez provere.

   Posle testa ga vrati:

   ```powershell
   docker compose start users-service
   ```

## Automatizovane provere

```powershell
cd backend/users-service
go test ./...

cd ../api-gateway
go test ./...

cd ../files-service
go test ./internal/users ./internal/config
```

Testovi pokrivaju generisanje i ponovno koriscenje sertifikata, HTTPS poziv
endpointa za kvotu sa pouzdanim sertifikatom, TLS gresku, kao i `502` odgovor
gateway-a kada Users servis nije dostupan.
