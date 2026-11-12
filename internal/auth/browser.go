// Package auth imports LeetCode session cookies from Chromium-based browsers
// (Brave Origin, Brave, Chrome) on macOS and Linux.
package auth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

type keychainItem struct{ service, account string }

// Browser describes where a Chromium-based browser keeps its profile data.
type Browser struct {
	Key      string
	Name     string
	darwin   string // relative to ~/Library/Application Support
	linux    string // relative to ~/.config
	keychain []keychainItem
	linuxApp string // libsecret "application" attribute
}

var Browsers = []Browser{
	{
		Key: "brave-origin", Name: "Brave Origin",
		darwin: "BraveSoftware/Brave-Origin", linux: "BraveSoftware/Brave-Origin",
		keychain: []keychainItem{{"Brave Origin Safe Storage", "Brave Origin"}, {"Brave Safe Storage", "Brave"}},
		linuxApp: "brave",
	},
	{
		Key: "brave", Name: "Brave",
		darwin: "BraveSoftware/Brave-Browser", linux: "BraveSoftware/Brave-Browser",
		keychain: []keychainItem{{"Brave Safe Storage", "Brave"}},
		linuxApp: "brave",
	},
	{
		Key: "chrome", Name: "Chrome",
		darwin: "Google/Chrome", linux: "google-chrome",
		keychain: []keychainItem{{"Chrome Safe Storage", "Chrome"}},
		linuxApp: "chrome",
	},
}

// Cookies are the two values LeetCode needs for authenticated requests.
type Cookies struct {
	Session string
	CSRF    string
	Source  string // e.g. "Brave Origin (Default)"
}

// Import tries the requested browser ("auto" tries all in order) and returns
// the first profile with both LEETCODE_SESSION and csrftoken.
func Import(which string) (Cookies, error) {
	if which == "none" {
		return Cookies{}, errors.New("browser cookie import disabled (leetcode.browser = \"none\")")
	}
	var errs []string
	for _, b := range Browsers {
		if which != "auto" && which != "" && which != b.Key {
			continue
		}
		c, err := b.importCookies()
		if err == nil {
			return c, nil
		}
		errs = append(errs, fmt.Sprintf("%s: %v", b.Name, err))
	}
	if len(errs) == 0 {
		return Cookies{}, fmt.Errorf("unknown browser %q (want auto, brave-origin, brave, chrome)", which)
	}
	return Cookies{}, errors.New(strings.Join(errs, "; "))
}

func (b Browser) root() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", b.darwin), nil
	case "linux":
		base := os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			base = filepath.Join(home, ".config")
		}
		return filepath.Join(base, b.linux), nil
	default:
		return "", fmt.Errorf("cookie import unsupported on %s; set LEETCODE_SESSION/LEETCODE_CSRFTOKEN", runtime.GOOS)
	}
}

type rawCookie struct {
	name    string
	enc     []byte
	plain   string
	expires int64
}

type profileCookies struct {
	profile string
	version int
	cookies map[string]rawCookie
}

func (b Browser) importCookies() (Cookies, error) {
	root, err := b.root()
	if err != nil {
		return Cookies{}, err
	}
	if _, err := os.Stat(root); err != nil {
		return Cookies{}, errors.New("not installed")
	}
	profiles, err := profileDirs(root)
	if err != nil {
		return Cookies{}, err
	}
	var found []profileCookies
	for _, p := range profiles {
		db := cookieDB(filepath.Join(root, p))
		if db == "" {
			continue
		}
		pc, err := readCookieDB(db)
		if err != nil {
			continue
		}
		if _, ok := pc.cookies["LEETCODE_SESSION"]; !ok {
			continue
		}
		if _, ok := pc.cookies["csrftoken"]; !ok {
			continue
		}
		pc.profile = p
		found = append(found, pc)
	}
	if len(found) == 0 {
		return Cookies{}, errors.New("no leetcode.com login found (sign in to leetcode.com in this browser)")
	}
	// Prefer the profile whose session expires last (most recently logged in).
	sort.SliceStable(found, func(i, j int) bool {
		return found[i].cookies["LEETCODE_SESSION"].expires > found[j].cookies["LEETCODE_SESSION"].expires
	})
	pc := found[0]

	key, err := b.key()
	if err != nil {
		return Cookies{}, err
	}
	session, err := decrypt(key, pc.cookies["LEETCODE_SESSION"], pc.version)
	if err != nil {
		return Cookies{}, fmt.Errorf("decrypt session: %w", err)
	}
	csrf, err := decrypt(key, pc.cookies["csrftoken"], pc.version)
	if err != nil {
		return Cookies{}, fmt.Errorf("decrypt csrftoken: %w", err)
	}
	return Cookies{Session: session, CSRF: csrf, Source: fmt.Sprintf("%s (%s)", b.Name, pc.profile)}, nil
}

func profileDirs(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && (e.Name() == "Default" || strings.HasPrefix(e.Name(), "Profile ")) {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func cookieDB(profileDir string) string {
	for _, p := range []string{filepath.Join(profileDir, "Network", "Cookies"), filepath.Join(profileDir, "Cookies")} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// readCookieDB copies the (possibly locked) SQLite DB and queries it with the
// sqlite3 CLI, which ships with macOS and most Linux distros.
func readCookieDB(path string) (profileCookies, error) {
	sqlite, err := exec.LookPath("sqlite3")
	if err != nil {
		return profileCookies{}, errors.New("sqlite3 not found in PATH")
	}
	tmpDir, err := os.MkdirTemp("", "leetbub-cookies-")
	if err != nil {
		return profileCookies{}, err
	}
	defer os.RemoveAll(tmpDir)
	tmp := filepath.Join(tmpDir, "Cookies")
	if err := copyFile(path, tmp); err != nil {
		return profileCookies{}, err
	}
	for _, suffix := range []string{"-wal", "-journal"} {
		_ = copyFile(path+suffix, tmp+suffix)
	}

	const q = `select value from meta where key='version';
select name, hex(encrypted_value), value, expires_utc from cookies
 where host_key in ('leetcode.com', '.leetcode.com', 'www.leetcode.com')
   and name in ('LEETCODE_SESSION', 'csrftoken')
 order by expires_utc;`
	out, err := exec.Command(sqlite, "-readonly", "-separator", "\t", tmp, q).Output()
	if err != nil {
		return profileCookies{}, fmt.Errorf("sqlite3: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	pc := profileCookies{cookies: map[string]rawCookie{}}
	if len(lines) > 0 {
		pc.version, _ = strconv.Atoi(strings.TrimSpace(lines[0]))
		lines = lines[1:]
	}
	for _, ln := range lines {
		f := strings.Split(ln, "\t")
		if len(f) < 4 {
			continue
		}
		enc, err := hex.DecodeString(f[1])
		if err != nil {
			continue
		}
		exp, _ := strconv.ParseInt(f[3], 10, 64)
		// Ordered by expiry, so later rows (longest-lived) win.
		pc.cookies[f[0]] = rawCookie{name: f[0], enc: enc, plain: f[2], expires: exp}
	}
	return pc, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// key derives the AES key from the browser's "Safe Storage" secret.
func (b Browser) key() ([]byte, error) {
	var password string
	iterations := 1
	switch runtime.GOOS {
	case "darwin":
		iterations = 1003
		var lastErr error
		for _, item := range b.keychain {
			out, err := exec.Command("security", "find-generic-password", "-w", "-s", item.service, "-a", item.account).Output()
			if err == nil {
				password = strings.TrimSpace(string(out))
				break
			}
			lastErr = err
		}
		if password == "" {
			return nil, fmt.Errorf("keychain access to %q denied or missing: %v", b.keychain[0].service, lastErr)
		}
	case "linux":
		password = "peanuts"
		if out, err := exec.Command("secret-tool", "lookup", "application", b.linuxApp).Output(); err == nil && len(bytes.TrimSpace(out)) > 0 {
			password = strings.TrimSpace(string(out))
		}
	}
	return pbkdf2.Key(sha1.New, password, []byte("saltysalt"), iterations, 16)
}

func decrypt(key []byte, c rawCookie, dbVersion int) (string, error) {
	if len(c.enc) == 0 {
		return c.plain, nil
	}
	if len(c.enc) < 3 || (string(c.enc[:3]) != "v10" && string(c.enc[:3]) != "v11") {
		return "", errors.New("unsupported cookie encryption (app-bound?)")
	}
	data := c.enc[3:]
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return "", errors.New("bad ciphertext length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	iv := bytes.Repeat([]byte{' '}, aes.BlockSize)
	plain := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, data)
	pad := int(plain[len(plain)-1])
	if pad == 0 || pad > aes.BlockSize || pad > len(plain) {
		return "", errors.New("bad padding (wrong keychain secret?)")
	}
	plain = plain[:len(plain)-pad]
	// Chromium >= 130 (DB version 24) prefixes SHA256(host_key).
	if dbVersion >= 24 && len(plain) >= 32 {
		plain = plain[32:]
	}
	for _, ch := range plain {
		if ch < 0x20 || ch > 0x7e {
			return "", errors.New("decrypted value is not printable (wrong keychain secret?)")
		}
	}
	return string(plain), nil
}
