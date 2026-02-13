# go-project

Simple URL shortener in Go using only the standard library.

## Run
```powershell
go run .
```

Environment variables:
- `PORT` sets the server port (default `8080`).
- `BASE_URL` sets the base for generated short URLs (optional).

## Endpoints
- `GET /` HTML page with a form.
- `POST /shorten` Form submission with `url` field.
- `POST /api/shorten` JSON API.
- `GET /{code}` Redirects to the original URL.

## Examples
Shorten via JSON:
```powershell
curl -X POST http://localhost:8080/api/shorten `
  -H "Content-Type: application/json" `
  -d "{\"url\":\"https://example.com\"}"
```

Shorten via form:
```powershell
curl -X POST http://localhost:8080/shorten `
  -H "Content-Type: application/x-www-form-urlencoded" `
  -d "url=https://example.com"
```
