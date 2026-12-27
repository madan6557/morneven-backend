package gdrive

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"morneven.com/backend/internal/config"
	"morneven.com/backend/internal/security"
)

const (
	driveScope      = "https://www.googleapis.com/auth/drive"
	driveAPI        = "https://www.googleapis.com/drive/v3/files"
	defaultTokenURI = "https://oauth2.googleapis.com/token"
	folderMIME      = "application/vnd.google-apps.folder"
)

type Credentials struct {
	ClientEmail string
	PrivateKey  *rsa.PrivateKey
	TokenURI    string
}

type ProjectDriveFolder struct {
	FolderID   string `json:"folderId"`
	FolderName string `json:"folderName"`
	URL        string `json:"url"`
	Provider   string `json:"provider"`
	LinkedAt   string `json:"linkedAt"`
}

var (
	forbiddenFolderRe = regexp.MustCompile(`[\x00-\x1f\x7f/\\:*?"<>|]`)
	multiSpaceRe      = regexp.MustCompile(`\s+`)
	multiDashRe       = regexp.MustCompile(`-{2,}`)
	tokenMu           sync.Mutex
	cachedEmail       string
	cachedTok         string
	cachedExp         time.Time
)

func ParseServiceAccount(raw string) *Credentials {
	in := strings.TrimSpace(raw)
	if in == "" {
		return nil
	}
	jsonText := in
	if !strings.HasPrefix(in, "{") {
		decoded, err := base64.StdEncoding.DecodeString(in)
		if err != nil {
			return nil
		}
		jsonText = strings.TrimSpace(string(decoded))
	}
	var parsed struct {
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal([]byte(jsonText), &parsed); err != nil {
		return nil
	}
	email := strings.TrimSpace(parsed.ClientEmail)
	rawKey := strings.ReplaceAll(parsed.PrivateKey, "\\n", "\n")
	if email == "" || rawKey == "" {
		return nil
	}
	block, _ := pem.Decode([]byte(rawKey))
	if block == nil {
		return nil
	}
	var rsaKey *rsa.PrivateKey
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, _ = k.(*rsa.PrivateKey)
	} else if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		rsaKey = k
	}
	if rsaKey == nil {
		return nil
	}
	tokURI := defaultTokenURI
	if strings.HasPrefix(parsed.TokenURI, "https://") {
		tokURI = parsed.TokenURI
	}
	return &Credentials{ClientEmail: email, PrivateKey: rsaKey, TokenURI: tokURI}
}

func IsConfigured(cfg *config.Config) bool {
	return ParseServiceAccount(cfg.GDriveSAJSON) != nil && (cfg.GDriveProjectsID != "" || cfg.GDriveRootID != "")
}

func SanitizeFolderName(title string) string {
	s := forbiddenFolderRe.ReplaceAllString(title, "-")
	s = multiSpaceRe.ReplaceAllString(s, " ")
	s = multiDashRe.ReplaceAllString(s, "-")
	s = strings.TrimSpace(s)
	if len(s) > 100 {
		s = s[:100]
	}
	if s == "" {
		return "Untitled-Project"
	}
	return s
}

func ExtractProjectDriveMeta(meta map[string]any) *ProjectDriveFolder {
	if meta == nil {
		return nil
	}
	drive, ok := meta["drive"].(map[string]any)
	if !ok {
		return nil
	}
	u, _ := drive["url"].(string)
	fid, _ := drive["folderId"].(string)
	fname, _ := drive["folderName"].(string)
	linkedAt, _ := drive["linkedAt"].(string)
	u, fid, fname = strings.TrimSpace(u), strings.TrimSpace(fid), strings.TrimSpace(fname)
	if u == "" || fid == "" || !strings.HasPrefix(strings.ToLower(u), "https://") {
		return nil
	}
	if fname == "" {
		fname = fid
	}
	return &ProjectDriveFolder{FolderID: fid, FolderName: fname, URL: u, Provider: "google-drive", LinkedAt: linkedAt}
}

func getAccessToken(ctx context.Context, creds *Credentials, client *http.Client) (string, error) {
	tokenMu.Lock()
	if cachedEmail == creds.ClientEmail && time.Now().Add(time.Minute).Before(cachedExp) && cachedTok != "" {
		tok := cachedTok
		tokenMu.Unlock()
		return tok, nil
	}
	tokenMu.Unlock()

	now := time.Now().Unix()
	hdrJSON, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claimJSON, _ := json.Marshal(map[string]any{
		"iss": creds.ClientEmail, "scope": driveScope, "aud": creds.TokenURI, "iat": now, "exp": now + 3600,
	})
	signing := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." + base64.RawURLEncoding.EncodeToString(claimJSON)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, creds.PrivateKey, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	assertion := signing + "." + base64.RawURLEncoding.EncodeToString(sig)

	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", assertion)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, creds.TokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("drive token request failed (%d)", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.AccessToken == "" {
		return "", fmt.Errorf("drive token response missing access_token")
	}
	if out.ExpiresIn <= 0 {
		out.ExpiresIn = 3600
	}
	tokenMu.Lock()
	cachedEmail = creds.ClientEmail
	cachedTok = out.AccessToken
	cachedExp = time.Now().Add(time.Duration(out.ExpiresIn) * time.Second)
	tokenMu.Unlock()
	return out.AccessToken, nil
}

func EnsureProjectFolder(ctx context.Context, cfg *config.Config, title string) *ProjectDriveFolder {
	creds := ParseServiceAccount(cfg.GDriveSAJSON)
	parentID := cfg.GDriveProjectsID
	if parentID == "" {
		parentID = cfg.GDriveRootID
	}
	if creds == nil || parentID == "" {
		return nil
	}
	folderName := SanitizeFolderName(title)
	client := security.ProxyHTTPClient(10 * time.Second)
	tok, err := getAccessToken(ctx, creds, client)
	if err != nil {
		return nil
	}
	escaped := strings.ReplaceAll(strings.ReplaceAll(folderName, `\`, `\\`), `'`, `\'`)
	q := fmt.Sprintf("name = '%s' and '%s' in parents and mimeType = '%s' and trashed = false", escaped, parentID, folderMIME)
	searchURL := driveAPI + "?q=" + url.QueryEscape(q) + "&fields=files(id,name,webViewLink)&pageSize=1&supportsAllDrives=true&includeItemsFromAllDrives=true"
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, searchURL, nil); err == nil {
		req.Header.Set("Authorization", "Bearer "+tok)
		if resp, err := client.Do(req); err == nil {
			var found struct {
				Files []struct {
					ID          string `json:"id"`
					Name        string `json:"name"`
					WebViewLink string `json:"webViewLink"`
				} `json:"files"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&found)
			_ = resp.Body.Close()
			if len(found.Files) > 0 && found.Files[0].ID != "" {
				link := found.Files[0].WebViewLink
				if link == "" {
					link = "https://drive.google.com/drive/folders/" + found.Files[0].ID
				}
				return &ProjectDriveFolder{
					FolderID: found.Files[0].ID, FolderName: found.Files[0].Name, URL: link,
					Provider: "google-drive", LinkedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
				}
			}
		}
	}
	bodyBytes, _ := json.Marshal(map[string]any{
		"name": folderName, "mimeType": folderMIME, "parents": []string{parentID},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, driveAPI+"?fields=id,name,webViewLink&supportsAllDrives=true", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	var created struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		WebViewLink string `json:"webViewLink"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil || created.ID == "" {
		return nil
	}
	link := created.WebViewLink
	if link == "" {
		link = "https://drive.google.com/drive/folders/" + created.ID
	}
	return &ProjectDriveFolder{
		FolderID: created.ID, FolderName: created.Name, URL: link,
		Provider: "google-drive", LinkedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}
}
