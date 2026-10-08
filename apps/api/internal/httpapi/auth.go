package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type authUser struct {
	ID    string
	Email string
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Server) register(c *gin.Context) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || !strings.Contains(in.Email, "@") || len(in.Password) < 8 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid email and password of at least 8 characters are required"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(500, gin.H{"error": "password hashing failed"})
		return
	}
	id := uuid.NewString()
	if _, err := s.db.ExecContext(c, `INSERT INTO users (id,email,password_hash) VALUES (?,?,?)`, id, strings.ToLower(strings.TrimSpace(in.Email)), string(hash)); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			c.JSON(409, gin.H{"error": "email already registered"})
			return
		}
		c.JSON(500, gin.H{"error": "user creation failed"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": id, "email": strings.ToLower(strings.TrimSpace(in.Email))})
}

func (s *Server) login(c *gin.Context) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "invalid request"})
		return
	}
	var u authUser
	var hash string
	err := s.db.QueryRowContext(c, `SELECT id,email,password_hash FROM users WHERE email=?`, strings.ToLower(strings.TrimSpace(in.Email))).Scan(&u.ID, &u.Email, &hash)
	if err == sql.ErrNoRows || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		c.JSON(401, gin.H{"error": "invalid credentials"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "authentication failed"})
		return
	}
	token, err := randomToken()
	if err != nil {
		c.JSON(500, gin.H{"error": "session creation failed"})
		return
	}
	expires := time.Now().UTC().Add(30 * 24 * time.Hour)
	if _, err := s.db.ExecContext(c, `INSERT INTO sessions (id,user_id,token_hash,expires_at) VALUES (?,?,?,?)`, uuid.NewString(), u.ID, tokenHash(token), expires); err != nil {
		c.JSON(500, gin.H{"error": "session persistence failed"})
		return
	}
	c.JSON(200, gin.H{"token": token, "expires_at": expires, "user": u})
}

func (s *Server) authMiddleware(require bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		auth := c.GetHeader("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			if require {
				c.JSON(401, gin.H{"error": "authentication required"})
				c.Abort()
				return
			}
			c.Next()
			return
		}
		var userID string
		err := s.db.QueryRowContext(c, `SELECT user_id FROM sessions WHERE token_hash=? AND expires_at > NOW(6)`, tokenHash(strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")))).Scan(&userID)
		if err == nil {
			c.Set("user_id", userID)
			c.Next()
			return
		}
		if require {
			c.JSON(401, gin.H{"error": "invalid or expired session"})
			c.Abort()
			return
		}
		c.Next()
	}
}

func userIDFromContext(c *gin.Context) string { v, _ := c.Get("user_id"); s, _ := v.(string); return s }
