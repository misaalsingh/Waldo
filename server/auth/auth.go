package auth

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"gopkg.in/yaml.v3"
)

type User struct {
	Username     string `yaml:"username"`
	PasswordHash string `yaml:"password_hash"`
}

type usersFile struct {
	Users []User `yaml:"users"`
}

// UserStore manages user accounts stored in a YAML file.
type UserStore struct {
	mu   sync.RWMutex
	path string
}

// NewUserStore creates a UserStore backed by the given file path.
func NewUserStore(path string) *UserStore {
	return &UserStore{path: path}
}

// DefaultUserStore returns a UserStore at ~/.waldo/users.yaml.
func DefaultUserStore() *UserStore {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot determine home directory: %v\n", err)
		os.Exit(1)
	}
	return NewUserStore(filepath.Join(home, ".waldo", "users.yaml"))
}

func (s *UserStore) load() (usersFile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadUnlocked()
}

func (s *UserStore) loadUnlocked() (usersFile, error) {
	var uf usersFile
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return uf, nil
		}
		return uf, err
	}
	if err := yaml.Unmarshal(data, &uf); err != nil {
		return uf, fmt.Errorf("invalid users.yaml: %w", err)
	}
	return uf, nil
}

func (s *UserStore) save(uf usersFile) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := yaml.Marshal(uf)
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0600)
}

// CreateUser adds a new user with a bcrypt-hashed password.
func (s *UserStore) CreateUser(username, password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	uf, err := s.loadUnlocked()
	if err != nil {
		return err
	}

	for _, u := range uf.Users {
		if u.Username == username {
			return fmt.Errorf("user %q already exists", username)
		}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("bcrypt hash failed: %w", err)
	}

	uf.Users = append(uf.Users, User{
		Username:     username,
		PasswordHash: string(hash),
	})
	return s.save(uf)
}

// DeleteUser removes a user by username.
func (s *UserStore) DeleteUser(username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	uf, err := s.loadUnlocked()
	if err != nil {
		return err
	}

	found := false
	filtered := make([]User, 0, len(uf.Users))
	for _, u := range uf.Users {
		if u.Username == username {
			found = true
			continue
		}
		filtered = append(filtered, u)
	}
	if !found {
		return fmt.Errorf("user %q not found", username)
	}
	uf.Users = filtered
	return s.save(uf)
}

// ListUsers returns all usernames.
func (s *UserStore) ListUsers() ([]string, error) {
	uf, err := s.load()
	if err != nil {
		return nil, err
	}
	names := make([]string, len(uf.Users))
	for i, u := range uf.Users {
		names[i] = u.Username
	}
	return names, nil
}

// Verify checks if the username/password combination is valid.
func (s *UserStore) Verify(username, password string) bool {
	uf, err := s.load()
	if err != nil {
		return false
	}
	for _, u := range uf.Users {
		if u.Username == username {
			return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil
		}
	}
	return false
}

// HasUsers returns true if at least one user is configured.
func (s *UserStore) HasUsers() bool {
	uf, err := s.load()
	if err != nil {
		return false
	}
	return len(uf.Users) > 0
}

// UnaryInterceptor returns a gRPC unary interceptor that enforces authentication.
// If no users are configured, the interceptor allows all requests (first-run experience).
func (s *UserStore) UnaryInterceptor() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req interface{},
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (interface{}, error) {
		if !s.HasUsers() {
			return handler(ctx, req)
		}

		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}

		usernames := md.Get("username")
		passwords := md.Get("password")
		if len(usernames) == 0 || len(passwords) == 0 {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}

		if !s.Verify(usernames[0], passwords[0]) {
			return nil, status.Error(codes.Unauthenticated, "authentication failed")
		}

		return handler(ctx, req)
	}
}

// StreamInterceptor returns a gRPC stream interceptor that enforces authentication.
// If no users are configured, the interceptor allows all requests (first-run experience).
func (s *UserStore) StreamInterceptor() grpc.StreamServerInterceptor {
	return func(
		srv interface{},
		ss grpc.ServerStream,
		info *grpc.StreamServerInfo,
		handler grpc.StreamHandler,
	) error {
		if !s.HasUsers() {
			return handler(srv, ss)
		}

		md, ok := metadata.FromIncomingContext(ss.Context())
		if !ok {
			return status.Error(codes.Unauthenticated, "authentication required")
		}

		usernames := md.Get("username")
		passwords := md.Get("password")
		if len(usernames) == 0 || len(passwords) == 0 {
			return status.Error(codes.Unauthenticated, "authentication required")
		}

		if !s.Verify(usernames[0], passwords[0]) {
			return status.Error(codes.Unauthenticated, "authentication failed")
		}

		return handler(srv, ss)
	}
}
