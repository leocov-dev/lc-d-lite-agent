package passwd

import (
	"strings"
	"testing"
)

// Test vectors from https://www.akkadia.org/drepper/SHA-crypt.txt.
func TestVectors(t *testing.T) {
	cases := []struct{ salt, key, want string }{
		{"$6$saltstring", "Hello world!",
			"$6$saltstring$svn8UoSVapNtMuq1ukKS4tPQd8iKwSMHWjl/O817G3uBnIFNjnQJuesI68u4OTLiBFdcbYEdFCoEOfaS35inz1"},
		{"$6$rounds=10000$saltstringsaltstring", "Hello world!",
			"$6$rounds=10000$saltstringsaltst$OW1/O6BYHV6BcXZu8QVeXbDWra3Oeqh0sbHbbMCVNSnCM/UrjmM0Dp8vOuZeHBy/YTBmSK6H9qs/y3RnOaw5v."},
		{"$6$rounds=5000$toolongsaltstring", "This is just a test",
			"$6$rounds=5000$toolongsaltstrin$lQ8jolhgVRVhY4b5pZKaysCLi0QBxGoNeKQzQ3glMhwllF7oGDZxUhx1yxdYcz/e1JSbq3y6JMxxl8audkUEm0"},
		{"$6$rounds=1400$anotherlongsaltstring", "a very much longer text to encrypt.  This one even stretches over morethan one line.",
			"$6$rounds=1400$anotherlongsalts$POfYwTEok97VWcjxIiSOjiykti.o/pQs.wPvMxQ6Fm7I6IoYN3CmLs66x9t0oSwbtEW7o7UmJEiDwGqd8p4ur1"},
		{"$6$rounds=10$roundstoolow", "the minimum number is still observed",
			"$6$rounds=1000$roundstoolow$kUMsbe306n21p9R.FRkW3IGn.S9NPN0x50YhH1xhLsPuWGsUSklZt58jaTfF4ZEQpyUNGc0dqbpBYYBaHHrsX."},
	}
	for _, c := range cases {
		salt, rounds, explicit, err := parse(c.salt + "$")
		if err != nil {
			t.Fatal(err)
		}
		if got := crypt(c.key, salt, rounds, explicit); got != c.want {
			t.Errorf("crypt(%q, %q)\n got %s\nwant %s", c.key, c.salt, got, c.want)
		}
		if !Check(c.key, c.want) {
			t.Errorf("Check failed for %q", c.want)
		}
	}
}

func TestHashAndCheck(t *testing.T) {
	h, err := Hash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$6$rounds=100000$") {
		t.Fatalf("hash %q", h)
	}
	if !Check("correct horse", h) || Check("wrong", h) || Check("correct horse", "$y$j9T$abc") {
		t.Fatal("check results wrong")
	}
}
