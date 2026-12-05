// Copy of edge/agent/internal/passwd. Keep in sync.
// Package passwd hashes and checks the admin password with SHA-512 crypt
// ("$6$", Drepper's SHA-crypt), which glibc's crypt(3) and usermod accept,
// so one hash serves the console login and the management portal. Pure Go.
//
// The hash lives in <data>/admin/password-hash (0600); d-lite-admin-password
// applies it to the admin account at boot.
package passwd

import (
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"errors"
	"strconv"
	"strings"
)

const (
	defaultRounds = 100000 // ~0.3 s on a Zero 2 W; glibc default is 5000
	minRounds     = 1000
	maxRounds     = 999999999
	saltAlphabet  = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
)

// Hash returns a new "$6$rounds=N$salt$hash" string for password.
func Hash(password string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	salt := make([]byte, 16)
	for i, v := range b {
		salt[i] = saltAlphabet[int(v)%len(saltAlphabet)]
	}
	return crypt(password, string(salt), defaultRounds, true), nil
}

// Check reports whether password matches a "$6$" hash.
func Check(password, hash string) bool {
	salt, rounds, explicit, err := parse(hash)
	if err != nil {
		return false
	}
	got := crypt(password, salt, rounds, explicit)
	return subtle.ConstantTimeCompare([]byte(got), []byte(hash)) == 1
}

func parse(hash string) (salt string, rounds int, explicit bool, err error) {
	if !strings.HasPrefix(hash, "$6$") {
		return "", 0, false, errors.New("passwd: not a $6$ hash")
	}
	rest := hash[3:]
	rounds = 5000
	if strings.HasPrefix(rest, "rounds=") {
		n, r, ok := strings.Cut(rest[7:], "$")
		if !ok {
			return "", 0, false, errors.New("passwd: bad rounds")
		}
		v, err := strconv.Atoi(n)
		if err != nil {
			return "", 0, false, errors.New("passwd: bad rounds")
		}
		rounds = min(max(v, minRounds), maxRounds)
		explicit, rest = true, r
	}
	salt, _, ok := strings.Cut(rest, "$")
	if !ok {
		return "", 0, false, errors.New("passwd: no hash")
	}
	return salt, rounds, explicit, nil
}

// crypt implements SHA-512 crypt as specified at
// https://www.akkadia.org/drepper/SHA-crypt.txt.
func crypt(password, salt string, rounds int, explicitRounds bool) string {
	if len(salt) > 16 {
		salt = salt[:16]
	}
	p, s := []byte(password), []byte(salt)

	b := sha512.New()
	b.Write(p)
	b.Write(s)
	b.Write(p)
	sumB := b.Sum(nil)

	a := sha512.New()
	a.Write(p)
	a.Write(s)
	for i := len(p); i > 0; i -= 64 {
		a.Write(sumB[:min(i, 64)])
	}
	for i := len(p); i > 0; i >>= 1 {
		if i&1 != 0 {
			a.Write(sumB)
		} else {
			a.Write(p)
		}
	}
	sumA := a.Sum(nil)

	dp := sha512.New()
	for range p {
		dp.Write(p)
	}
	sumDP := dp.Sum(nil)
	pSeq := make([]byte, 0, len(p))
	for i := len(p); i > 0; i -= 64 {
		pSeq = append(pSeq, sumDP[:min(i, 64)]...)
	}

	ds := sha512.New()
	for i := 0; i < 16+int(sumA[0]); i++ {
		ds.Write(s)
	}
	sumDS := ds.Sum(nil)
	sSeq := make([]byte, 0, len(s))
	for i := len(s); i > 0; i -= 64 {
		sSeq = append(sSeq, sumDS[:min(i, 64)]...)
	}

	c := sumA
	for i := 0; i < rounds; i++ {
		h := sha512.New()
		if i&1 != 0 {
			h.Write(pSeq)
		} else {
			h.Write(c)
		}
		if i%3 != 0 {
			h.Write(sSeq)
		}
		if i%7 != 0 {
			h.Write(pSeq)
		}
		if i&1 != 0 {
			h.Write(c)
		} else {
			h.Write(pSeq)
		}
		c = h.Sum(nil)
	}

	var out strings.Builder
	out.WriteString("$6$")
	if explicitRounds {
		out.WriteString("rounds=" + strconv.Itoa(rounds) + "$")
	}
	out.WriteString(salt)
	out.WriteByte('$')
	order := [][3]int{
		{0, 21, 42}, {22, 43, 1}, {44, 2, 23}, {3, 24, 45}, {25, 46, 4}, {47, 5, 26}, {6, 27, 48},
		{28, 49, 7}, {50, 8, 29}, {9, 30, 51}, {31, 52, 10}, {53, 11, 32}, {12, 33, 54}, {34, 55, 13},
		{56, 14, 35}, {15, 36, 57}, {37, 58, 16}, {59, 17, 38}, {18, 39, 60}, {40, 61, 19}, {62, 20, 41},
	}
	for _, o := range order {
		b64(&out, uint(c[o[0]])<<16|uint(c[o[1]])<<8|uint(c[o[2]]), 4)
	}
	b64(&out, uint(c[63]), 2)
	return out.String()
}

func b64(out *strings.Builder, v uint, n int) {
	for ; n > 0; n-- {
		out.WriteByte(saltAlphabet[v&0x3f])
		v >>= 6
	}
}
