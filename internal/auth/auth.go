package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrUnauthorized = errors.New("authentication required")
	ErrInvalidToken = errors.New("invalid or consumed setup token")
)

type FileStore struct {
	path string
}

type Status struct {
	Initialized         bool   `json:"initialized"`
	HasActiveSetupToken bool   `json:"hasActiveSetupToken"`
	SetupTokenKind      string `json:"setupTokenKind,omitempty"`
}

type Session struct {
	Token    string `json:"token"`
	Username string `json:"username"`
}

type Admin struct {
	Username string `json:"username"`
}

type state struct {
	Admin        *adminRecord             `json:"admin,omitempty"`
	SetupToken   *setupTokenRecord        `json:"setupToken,omitempty"`
	Sessions     map[string]sessionRecord `json:"sessions,omitempty"`
	GeneratedAt  time.Time                `json:"generatedAt,omitempty"`
	LastModified time.Time                `json:"lastModified,omitempty"`
}

type adminRecord struct {
	Username     string `json:"username"`
	PasswordHash string `json:"passwordHash"`
	Salt         string `json:"salt"`
}

type setupTokenRecord struct {
	Kind      string    `json:"kind"`
	TokenHash string    `json:"tokenHash"`
	Salt      string    `json:"salt"`
	CreatedAt time.Time `json:"createdAt"`
	Consumed  bool      `json:"consumed"`
}

type sessionRecord struct {
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"createdAt"`
}

func NewFileStore(path string) *FileStore {
	return &FileStore{path: path}
}

func (s *FileStore) Status() (Status, error) {
	current, err := s.load()
	if err != nil {
		return Status{}, err
	}
	status := Status{Initialized: current.Admin != nil}
	if current.SetupToken != nil && !current.SetupToken.Consumed {
		status.HasActiveSetupToken = true
		status.SetupTokenKind = current.SetupToken.Kind
	}
	return status, nil
}

func (s *FileStore) GenerateSetupToken(kind string) (string, error) {
	if kind == "" {
		kind = "initialization"
	}
	current, err := s.load()
	if err != nil {
		return "", err
	}
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	salt, err := randomToken()
	if err != nil {
		return "", err
	}
	current.SetupToken = &setupTokenRecord{Kind: kind, Salt: salt, TokenHash: hashSecret(token, salt), CreatedAt: time.Now().UTC()}
	return token, s.save(current)
}

func (s *FileStore) CreateFirstAdministrator(token, username, password string) error {
	current, err := s.load()
	if err != nil {
		return err
	}
	if current.Admin != nil {
		return fmt.Errorf("local administrator already exists")
	}
	if err := verifySetupToken(current.SetupToken, token, "initialization", "recovery"); err != nil {
		return err
	}
	admin, err := newAdmin(username, password)
	if err != nil {
		return err
	}
	current.Admin = admin
	current.SetupToken.Consumed = true
	return s.save(current)
}

func (s *FileStore) ResetPassword(token, username, password string) error {
	current, err := s.load()
	if err != nil {
		return err
	}
	if current.Admin == nil {
		return fmt.Errorf("local administrator is not initialized")
	}
	if err := verifySetupToken(current.SetupToken, token, "recovery"); err != nil {
		return err
	}
	admin, err := newAdmin(username, password)
	if err != nil {
		return err
	}
	current.Admin = admin
	current.SetupToken.Consumed = true
	current.Sessions = map[string]sessionRecord{}
	return s.save(current)
}

func (s *FileStore) Login(username, password string) (Session, error) {
	current, err := s.load()
	if err != nil {
		return Session{}, err
	}
	if current.Admin == nil || current.Admin.Username != strings.TrimSpace(username) || !equalHash(current.Admin.PasswordHash, hashSecret(password, current.Admin.Salt)) {
		return Session{}, ErrUnauthorized
	}
	token, err := randomToken()
	if err != nil {
		return Session{}, err
	}
	if current.Sessions == nil {
		current.Sessions = map[string]sessionRecord{}
	}
	current.Sessions[token] = sessionRecord{Username: current.Admin.Username, CreatedAt: time.Now().UTC()}
	if err := s.save(current); err != nil {
		return Session{}, err
	}
	return Session{Token: token, Username: current.Admin.Username}, nil
}

func (s *FileStore) Authenticate(token string) (Admin, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Admin{}, ErrUnauthorized
	}
	current, err := s.load()
	if err != nil {
		return Admin{}, err
	}
	session, ok := current.Sessions[token]
	if !ok || current.Admin == nil || session.Username != current.Admin.Username {
		return Admin{}, ErrUnauthorized
	}
	return Admin{Username: session.Username}, nil
}

func (s *FileStore) load() (state, error) {
	content, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return state{Sessions: map[string]sessionRecord{}, GeneratedAt: time.Now().UTC()}, nil
	}
	if err != nil {
		return state{}, err
	}
	var current state
	if err := json.Unmarshal(content, &current); err != nil {
		return state{}, err
	}
	if current.Sessions == nil {
		current.Sessions = map[string]sessionRecord{}
	}
	return current, nil
}

func (s *FileStore) save(current state) error {
	current.LastModified = time.Now().UTC()
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	content, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, append(content, '\n'), 0o600)
}

func verifySetupToken(record *setupTokenRecord, token string, allowedKinds ...string) error {
	if record == nil || record.Consumed {
		return ErrInvalidToken
	}
	allowed := false
	for _, kind := range allowedKinds {
		if record.Kind == kind {
			allowed = true
			break
		}
	}
	if !allowed || !equalHash(record.TokenHash, hashSecret(token, record.Salt)) {
		return ErrInvalidToken
	}
	return nil
}

func newAdmin(username, password string) (*adminRecord, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, fmt.Errorf("username is required")
	}
	if len(password) < 8 {
		return nil, fmt.Errorf("password must be at least 8 characters")
	}
	salt, err := randomToken()
	if err != nil {
		return nil, err
	}
	return &adminRecord{Username: username, Salt: salt, PasswordHash: hashSecret(password, salt)}, nil
}

func randomToken() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

func hashSecret(secret, salt string) string {
	key := []byte(salt)
	digest := []byte(secret)
	for range 12000 {
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write(digest)
		digest = mac.Sum(nil)
	}
	return base64.RawURLEncoding.EncodeToString(digest)
}

func equalHash(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
