
$ErrorActionPreference = "Stop"

$certsPath = (Resolve-Path ".\certs").Path

$commands = @(
    "apk add --no-cache openssl"
    "openssl genrsa -out /certs/ca.key 4096"
    "openssl req -x509 -new -key /certs/ca.key -sha256 -days 3650 -out /certs/ca.crt -subj '/CN=Google Drive Internal CA'"
    "openssl genrsa -out /certs/users.key 2048"
    "openssl req -new -key /certs/users.key -out /tmp/users.csr -subj '/CN=users-service'"
    "openssl x509 -req -in /tmp/users.csr -CA /certs/ca.crt -CAkey /certs/ca.key -CAcreateserial -out /certs/users.crt -days 825 -sha256 -extfile <(printf 'basicConstraints=CA:FALSE\nkeyUsage=digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:users-service\n')"
    "openssl genrsa -out /certs/files.key 2048"
    "openssl req -new -key /certs/files.key -out /tmp/files.csr -subj '/CN=files-service'"
    "openssl x509 -req -in /tmp/files.csr -CA /certs/ca.crt -CAkey /certs/ca.key -CAcreateserial -out /certs/files.crt -days 825 -sha256 -extfile <(printf 'basicConstraints=CA:FALSE\nkeyUsage=digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:files-service\n')"
    "openssl genrsa -out /certs/notifications.key 2048"
    "openssl req -new -key /certs/notifications.key -out /tmp/notifications.csr -subj '/CN=notifications-service'"
    "openssl x509 -req -in /tmp/notifications.csr -CA /certs/ca.crt -CAkey /certs/ca.key -CAcreateserial -out /certs/notifications.crt -days 825 -sha256 -extfile <(printf 'basicConstraints=CA:FALSE\nkeyUsage=digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:notifications-service\n')"
    "ls -l /certs"
)

$script = $commands -join "`n"

docker run --rm --mount "type=bind,source=$certsPath,target=/certs" alpine:3.20 sh -c $script

if ($LASTEXITCODE -ne 0) {
    throw "Generisanje sertifikata nije uspelo."
}
