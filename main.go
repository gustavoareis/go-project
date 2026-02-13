package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
)

const (
	codeLength   = 6
	maxURLLength = 2048
	alphabet     = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
)

type Store struct {
	mu        sync.RWMutex
	codeToURL map[string]string
	urlToCode map[string]string
}

func (s *Store) Shorten(rawURL string) (code string, existed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		if c, ok := s.urlToCode[rawURL]; ok {
			return c, true
		}
		c, err := randomCode(codeLength)
		if err != nil {
			return "", false
		}
		if _, ok := s.codeToURL[c]; ok {
			continue
		}
		s.codeToURL[c] = rawURL
		s.urlToCode[rawURL] = c
		return c, false
	}
}

func (s *Store) Resolve(code string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.codeToURL[code]
	return u, ok
}

func randomCode(length int) (string, error) {
	b := make([]byte, length)
	max := big.NewInt(int64(len(alphabet)))

	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = alphabet[n.Int64()]
	}
	return string(b), nil
}

func validateURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", errors.New("url is required")
	}
	if len(u) > maxURLLength {
		return "", errors.New("url is too long")
	}
	parsed, err := url.ParseRequestURI(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("invalid url (use http/https with host)")
	}
	return u, nil
}

type PageData struct {
	Error    string
	URL      string
	ShortURL string
}

var errGenerateCode = errors.New("could not generate code")

//go:embed templates/*.html static/*.css
var webFS embed.FS

var pageTmpl = template.Must(template.ParseFS(webFS, "templates/page.html"))

func renderPage(w http.ResponseWriter, data PageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pageTmpl.Execute(w, data); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}

func buildShortURL(r *http.Request, code string) string {
	if base := strings.TrimRight(os.Getenv("BASE_URL"), "/"); base != "" {
		return base + "/" + code
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/" + code
}

func shortenFromRawURL(r *http.Request, store *Store, rawURL string) (string, string, string, error) {
	cleaned, err := validateURL(rawURL)
	if err != nil {
		return "", "", "", err
	}

	code, _ := store.Shorten(cleaned)
	if code == "" {
		return "", "", "", errGenerateCode
	}

	return cleaned, code, buildShortURL(r, code), nil
}

func requireMethod(method string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		next(w, r)
	}
}

func handleAPIShorten(store *Store) http.HandlerFunc {
	type reqBody struct {
		URL string `json:"url"`
	}
	type respBody struct {
		Code     string `json:"code"`
		ShortURL string `json:"short_url"`
		URL      string `json:"url"`
	}

	return func(w http.ResponseWriter, r *http.Request) {
		var req reqBody
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}

		cleaned, code, shortURL, err := shortenFromRawURL(r, store, req.URL)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, errGenerateCode) {
				status = http.StatusInternalServerError
			}
			http.Error(w, err.Error(), status)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(respBody{
			Code:     code,
			ShortURL: shortURL,
			URL:      cleaned,
		})
	}
}

func handleFormShorten(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawURL := r.FormValue("url")
		data := PageData{URL: rawURL}

		cleaned, _, shortURL, err := shortenFromRawURL(r, store, rawURL)
		if err != nil {
			data.Error = err.Error()
			renderPage(w, data)
			return
		}

		data.URL = cleaned
		data.ShortURL = shortURL
		renderPage(w, data)
	}
}

func handleIndexOrRedirect(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			renderPage(w, PageData{})
			return
		}

		code := strings.TrimPrefix(r.URL.Path, "/")
		if code == "" || strings.Contains(code, "/") || !isValidCode(code) {
			http.NotFound(w, r)
			return
		}

		target, ok := store.Resolve(code)
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, target, http.StatusFound)
	}
}

func isValidCode(code string) bool {
	for _, c := range code {
		if !strings.ContainsRune(alphabet, c) {
			return false
		}
	}
	return true
}

func main() {
	store := &Store{
		codeToURL: make(map[string]string),
		urlToCode: make(map[string]string),
	}

	mux := http.NewServeMux()
	staticFS, err := fs.Sub(webFS, "static")
	if err != nil {
		log.Fatal(err)
	}
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))
	mux.HandleFunc("/api/shorten", requireMethod(http.MethodPost, handleAPIShorten(store)))
	mux.HandleFunc("/shorten", requireMethod(http.MethodPost, handleFormShorten(store)))
	mux.HandleFunc("/", requireMethod(http.MethodGet, handleIndexOrRedirect(store)))

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	addr := ":" + port
	log.Printf("listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
