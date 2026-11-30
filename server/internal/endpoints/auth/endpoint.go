package auth

import (
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/somtoJF/flightGIS/internal/model"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,31}$`)

type Endpoint struct {
	db      *gorm.DB
	session session
}

func NewEndpoint(db *gorm.DB, secret string, secure bool) *Endpoint {
	return &Endpoint{db: db, session: session{secret: []byte(secret), secure: secure}}
}

func (e *Endpoint) RegisterRoutes(router *gin.Engine) {
	routes := router.Group("/", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
	})
	routes.POST("/signup", e.Signup)
	routes.POST("/login", e.Login)
	routes.GET("/me", e.Me)
	routes.POST("/logout", e.Logout)
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func readCredentials(c *gin.Context) (credentials, bool) {
	var input credentials
	if c.ContentType() != "application/json" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Expected a JSON request"})
		return input, false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return input, false
	}
	input.Username = strings.ToLower(strings.TrimSpace(input.Username))
	if !usernamePattern.MatchString(input.Username) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Use 3–32 letters, numbers, hyphens or underscores. Start with a letter or number."})
		return input, false
	}
	if utf8.RuneCountInString(input.Password) < 8 || len(input.Password) > 72 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Password must be at least 8 characters and at most 72 bytes"})
		return input, false
	}
	return input, true
}

func (e *Endpoint) Signup(c *gin.Context) {
	input, ok := readCredentials(c)
	if !ok {
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		internalError(c, "hash password", err)
		return
	}
	user := model.User{Username: input.Username, PasswordHash: string(hash)}
	err = e.db.WithContext(c.Request.Context()).Create(&user).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		c.JSON(http.StatusConflict, gin.H{"error": "Username is taken"})
		return
	}
	if err != nil {
		internalError(c, "create user", err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": user})
}

func (e *Endpoint) Login(c *gin.Context) {
	input, ok := readCredentials(c)
	if !ok {
		return
	}

	var user model.User
	err := e.db.WithContext(c.Request.Context()).Where("username = ?", input.Username).First(&user).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		internalError(c, "look up login user", err)
		return
	}
	if err != nil || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(input.Password)) != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Username or password is incorrect"})
		return
	}
	if err := e.session.start(c.Writer, user.IdExternal); err != nil {
		internalError(c, "sign session token", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Signed in"})
}

func (e *Endpoint) Me(c *gin.Context) {
	user, ok := e.currentUser(c)
	if ok {
		c.JSON(http.StatusOK, gin.H{"data": user})
	}
}

type currentUserKey struct{}

func (e *Endpoint) RequireUser(c *gin.Context) {
	user, ok := e.currentUser(c)
	if !ok {
		c.Abort()
		return
	}
	c.Set(currentUserKey{}, user)
	c.Next()
}

func CurrentUser(c *gin.Context) model.User {
	return c.MustGet(currentUserKey{}).(model.User)
}

func (e *Endpoint) currentUser(c *gin.Context) (model.User, bool) {
	var user model.User
	id, err := e.session.userID(c.Request)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return user, false
	}

	err = e.db.WithContext(c.Request.Context()).Where("id_external = ?", id).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return user, false
	}
	if err != nil {
		internalError(c, "look up current user", err)
		return user, false
	}
	return user, true
}

func (e *Endpoint) Logout(c *gin.Context) {
	e.session.clear(c.Writer)
	c.Status(http.StatusNoContent)
}

func internalError(c *gin.Context, operation string, err error) {
	slog.ErrorContext(c.Request.Context(), operation, "error", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "Something went wrong"})
}
