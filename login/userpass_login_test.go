package login

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestUserPassLoginFailCode(t *testing.T) {
	other := errors.New("db down")
	for _, c := range []struct {
		name     string
		unified  bool
		err      error
		expect   FailCode
		expectOK bool
	}{
		{name: "default not found", err: ErrUserNotFound, expect: FailCodeIncorrectAccountNameOrPassword, expectOK: true},
		{name: "default wrong password", err: ErrWrongPassword, expect: FailCodeIncorrectAccountNameOrPassword, expectOK: true},
		{name: "default locked", err: ErrUserLocked, expect: FailCodeUserLocked, expectOK: true},
		{name: "default get locked", err: ErrUserGetLocked, expect: FailCodeUserLocked, expectOK: true},
		{name: "default other", err: other, expectOK: false},
		{name: "unified not found", unified: true, err: ErrUserNotFound, expect: FailCodeIncorrectAccountNameOrPassword, expectOK: true},
		{name: "unified wrong password", unified: true, err: ErrWrongPassword, expect: FailCodeIncorrectAccountNameOrPassword, expectOK: true},
		{name: "unified locked", unified: true, err: ErrUserLocked, expect: FailCodeIncorrectAccountNameOrPassword, expectOK: true},
		{name: "unified get locked", unified: true, err: ErrUserGetLocked, expect: FailCodeIncorrectAccountNameOrPassword, expectOK: true},
		{name: "unified other", unified: true, err: other, expectOK: false},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := New().Secret("test-secret").UnifiedLoginFailure(c.unified)
			code, ok := b.userPassLoginFailCode(c.err)
			if ok != c.expectOK || (ok && code != c.expect) {
				t.Fatalf("userPassLoginFailCode(%v) = (%v, %v), want (%v, %v)", c.err, code, ok, c.expect, c.expectOK)
			}
		})
	}
}

func TestDummyPasswordHash(t *testing.T) {
	h := dummyPasswordHash()
	cost, err := bcrypt.Cost(h)
	if err != nil {
		t.Fatal(err)
	}
	// Must match the cost used by UserPass.EncryptPassword so that a
	// not-found account takes as long as a wrong password.
	if cost != 10 {
		t.Fatalf("dummy hash cost = %d, want 10", cost)
	}
	if &dummyPasswordHash()[0] != &h[0] {
		t.Fatal("dummy hash must be generated once")
	}
	if compareDummyPassword("anything") {
		t.Fatal("dummy comparison must never succeed")
	}
}

type fakePassUser struct {
	ID uint
	UserPass
}

var fakePassUsers = map[string]*fakePassUser{}

func (*fakePassUser) FindUser(_ *gorm.DB, _ interface{}, account string) (interface{}, error) {
	u, ok := fakePassUsers[account]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return u, nil
}

func TestHasUsablePasswordHash(t *testing.T) {
	valid, err := bcrypt.GenerateFromPassword([]byte("pw"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		user   interface{}
		expect bool
	}{
		{name: "valid hash", user: &fakePassUser{UserPass: UserPass{Password: string(valid)}}, expect: true},
		{name: "empty hash", user: &fakePassUser{}, expect: false},
		{name: "invalid hash", user: &fakePassUser{UserPass: UserPass{Password: "not-a-bcrypt-hash"}}, expect: false},
		{name: "model without hash getter", user: struct{}{}, expect: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := hasUsablePasswordHash(c.user); got != c.expect {
				t.Fatalf("hasUsablePasswordHash = %v, want %v", got, c.expect)
			}
		})
	}
}

// Every failing path of authUserPass must spend one bcrypt comparison, so that
// response timing does not reveal whether an account exists, is locked, or has
// no usable password (e.g. an OAuth-only account).
func TestAuthUserPassTimingEqualization(t *testing.T) {
	valid, err := bcrypt.GenerateFromPassword([]byte("right"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	fakePassUsers = map[string]*fakePassUser{
		"normal": {ID: 1, UserPass: UserPass{Account: "normal", Password: string(valid)}},
		"locked": {ID: 2, UserPass: UserPass{Account: "locked", Password: string(valid), Locked: true, LockedAt: &now}},
		"oauth":  {ID: 3, UserPass: UserPass{Account: "oauth"}},
		"broken": {ID: 4, UserPass: UserPass{Account: "broken", Password: "garbage"}},
	}
	defer func() { fakePassUsers = map[string]*fakePassUser{} }()

	calls := 0
	orig := runDummyPasswordCompare
	runDummyPasswordCompare = func(password string) bool {
		calls++
		return false
	}
	defer func() { runDummyPasswordCompare = orig }()

	b := New().Secret("test-secret").UserModel(&fakePassUser{}).MaxRetryCount(0)
	for _, c := range []struct {
		account, password string
		expectErr         error
		expectDummy       int
	}{
		{account: "missing", password: "x", expectErr: ErrUserNotFound, expectDummy: 1},
		{account: "locked", password: "x", expectErr: ErrUserLocked, expectDummy: 1},
		{account: "oauth", password: "x", expectErr: ErrWrongPassword, expectDummy: 1},
		{account: "broken", password: "x", expectErr: ErrWrongPassword, expectDummy: 1},
		// real bcrypt comparison already spends the time
		{account: "normal", password: "x", expectErr: ErrWrongPassword, expectDummy: 0},
		{account: "normal", password: "right", expectErr: nil, expectDummy: 0},
	} {
		t.Run(c.account+"/"+c.password, func(t *testing.T) {
			calls = 0
			_, err := b.authUserPass(c.account, c.password)
			if err != c.expectErr {
				t.Fatalf("err = %v, want %v", err, c.expectErr)
			}
			if calls != c.expectDummy {
				t.Fatalf("dummy comparisons = %d, want %d", calls, c.expectDummy)
			}
		})
	}
}

type lockTestUser struct {
	ID        uint `gorm:"primarykey"`
	DeletedAt gorm.DeletedAt
	UserPass
}

// When the account gets locked by this attempt and afterUserLockedHook returns
// an error, unified mode must still emit the same fail code and input flash as
// any other failure; the default mode keeps its previous behavior.
func TestUserPassLoginGetLockedFlashes(t *testing.T) {
	for _, unified := range []bool{true, false} {
		t.Run(fmt.Sprintf("unified=%v", unified), func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Discard})
			if err != nil {
				t.Fatal(err)
			}
			// each connection to :memory: is a separate database
			if sqlDB, err := db.DB(); err == nil {
				sqlDB.SetMaxOpenConns(1)
			}
			if err := db.AutoMigrate(&lockTestUser{}); err != nil {
				t.Fatal(err)
			}
			u := &lockTestUser{UserPass: UserPass{Account: "alice", Password: "right"}}
			u.EncryptPassword()
			if err := db.Create(u).Error; err != nil {
				t.Fatal(err)
			}

			b := New().Secret("test-secret").DB(db).UserModel(&lockTestUser{}).
				MaxRetryCount(1).
				UnifiedLoginFailure(unified).
				AfterUserLocked(func(r *http.Request, user interface{}, extraVals ...interface{}) error {
					return &NoticeError{Level: NoticeLevel_Error, Message: "locked"}
				})

			form := url.Values{"account": {"alice"}, "password": {"wrong"}}
			r := httptest.NewRequest(http.MethodPost, "/auth/userpass/login", strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			b.userpassLogin(w, r)

			cookies := map[string]string{}
			for _, c := range w.Result().Cookies() {
				cookies[c.Name] = c.Value
			}
			fc, hasFC := cookies[failCodeFlashCookieName]
			_, hasInput := cookies[wrongLoginInputFlashCookieName]
			if unified {
				if fc != fmt.Sprint(FailCodeIncorrectAccountNameOrPassword) || !hasInput {
					t.Fatalf("unified mode: expected unified fail code and input flash, got %v", cookies)
				}
			} else if hasFC || hasInput {
				t.Fatalf("default mode: expected previous behavior (notice only), got %v", cookies)
			}
			if _, ok := cookies[noticeFlashCookieName]; !ok {
				t.Fatalf("expected hook notice flash, got %v", cookies)
			}
		})
	}
}

// sqlStateError stands in for a driver error such as *pgconn.PgError.
type sqlStateError string

func (e sqlStateError) Error() string    { return "SQLSTATE " + string(e) }
func (e sqlStateError) SQLState() string { return string(e) }

func TestUserLookupErr(t *testing.T) {
	other := errors.New("db down")
	for _, c := range []struct {
		name   string
		err    error
		expect error
	}{
		{name: "record not found", err: gorm.ErrRecordNotFound, expect: ErrUserNotFound},
		{name: "wrapped record not found", err: fmt.Errorf("find: %w", gorm.ErrRecordNotFound), expect: ErrUserNotFound},
		{name: "null character in a text value", err: sqlStateError("22021"), expect: ErrUserNotFound},
		{name: "non-numeric value for a numeric column", err: fmt.Errorf("find: %w", sqlStateError("22P02")), expect: ErrUserNotFound},
		{name: "number out of range for a numeric column", err: sqlStateError("22003"), expect: ErrUserNotFound},
		{name: "other SQLSTATE", err: sqlStateError("57014"), expect: sqlStateError("57014")},
		{name: "other error", err: other, expect: other},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := userLookupErr(c.err); got != c.expect {
				t.Fatalf("userLookupErr(%v) = %v, want %v", c.err, got, c.expect)
			}
		})
	}
}

type unstorableAccountUser struct {
	ID uint
	UserPass
}

func (*unstorableAccountUser) FindUser(_ *gorm.DB, _ interface{}, _ string) (interface{}, error) {
	return nil, sqlStateError("22021")
}

func TestAuthUserPassUnstorableAccountIsNotFound(t *testing.T) {
	b := New().Secret("test-secret").UserModel(&unstorableAccountUser{})
	if _, err := b.authUserPass("a\x00", "pw"); err != ErrUserNotFound {
		t.Fatalf("authUserPass() error = %v, want %v", err, ErrUserNotFound)
	}
}

func newLockTestDB(t *testing.T, accounts ...string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	// each connection to :memory: is a separate database
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&lockTestUser{}); err != nil {
		t.Fatal(err)
	}
	for _, a := range accounts {
		u := &lockTestUser{UserPass: UserPass{Account: a, Password: "right"}}
		u.EncryptPassword()
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// assertRedirectQuery checks that the redirect is a valid header value and that
// its query decodes back to want.
func assertRedirectQuery(t *testing.T, w *httptest.ResponseRecorder, path string, want map[string]string) {
	t.Helper()
	loc := w.Header().Get("Location")
	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d (Location %q)", w.Code, http.StatusFound, loc)
	}
	for _, c := range loc {
		if c < 0x20 || c == 0x7f {
			t.Fatalf("Location %q has a control character", loc)
		}
	}
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("Location %q: %v", loc, err)
	}
	if u.Path != path {
		t.Fatalf("Location path = %q, want %q", u.Path, path)
	}
	for k, v := range want {
		if got := u.Query().Get(k); got != v {
			t.Fatalf("Location %q: %s = %q, want %q", loc, k, got, v)
		}
	}
}

func postForm(target string, form url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

// The account typed on the forgot-password form goes back into the redirect
// URL; it must be encoded, whether or not the account exists.
func TestSendResetPasswordLinkEncodesAccount(t *testing.T) {
	t.Run("unstorable account", func(t *testing.T) {
		b := New().Secret("test-secret").UserModel(&unstorableAccountUser{})
		w := httptest.NewRecorder()
		b.sendResetPasswordLink(w, postForm("/auth/send-reset-password-link", url.Values{"account": {"a\x00"}}))
		assertRedirectQuery(t, w, b.resetPasswordLinkSentPageURL, map[string]string{"a": "a\x00"})
	})
	for _, exists := range []bool{false, true} {
		t.Run(fmt.Sprintf("account exists=%v", exists), func(t *testing.T) {
			account := "foo+bar@example.com&x=1"
			var accounts []string
			if exists {
				accounts = append(accounts, account)
			}
			b := New().Secret("test-secret").DB(newLockTestDB(t, accounts...)).UserModel(&lockTestUser{})
			w := httptest.NewRecorder()
			b.sendResetPasswordLink(w, postForm("/auth/send-reset-password-link", url.Values{"account": {account}}))
			assertRedirectQuery(t, w, b.resetPasswordLinkSentPageURL, map[string]string{"a": account})
		})
	}
}

// The user id and token posted to reset-password go back into the redirect URL
// when the reset fails; they must be encoded.
func TestDoResetPasswordEncodesFailRedirect(t *testing.T) {
	for _, target := range []string{"/auth/do-reset-password", "/auth/do-reset-password?totp=1"} {
		t.Run(target, func(t *testing.T) {
			b := New().Secret("test-secret").DB(newLockTestDB(t)).UserModel(&lockTestUser{})
			w := httptest.NewRecorder()
			b.doResetPassword(w, postForm(target, url.Values{
				"user_id": {"a\x00"}, "token": {"t&x=1"},
				"password": {"pw"}, "confirm_password": {"pw"},
			}))
			assertRedirectQuery(t, w, b.resetPasswordPageURL, map[string]string{"id": "a\x00", "token": "t&x=1"})
		})
	}
}
