// The legacy MD5 suite: test/LegacyMd5Test.java, controllers/legacy/MD5.crypt() beside play.libs.Codec.hexMD5().
//
// Java keeps two hashers because the rows written before the app's own signup flow carry whichever digest
// produced them, and models.forum.User.checkPassword() accepts either. In Go there is one hasher: auth.Hash
// is lowercase hex over the UTF-8 bytes, and the JVM default charset of MD5.crypt() is UTF-8 on JDK 17, so
// the two Java digests are the same string for every value the app ever accepted - the parity assertions
// below compare auth.Hash against a digest computed byte by byte instead of against a second implementation.
//
// The two Java guards have no counterpart, and are pinned rather than reproduced:
//
//   - MD5.crypt("") and MD5.crypt(null) raise IllegalArgumentException("String to encript cannot be null or
//     zero length"), so Java's login never compares a blank password against a stored hash. Go hashes the
//     empty string to d41d8cd98f00b204e9800998ecf8427e, and auth.Verify answers false for a real stored hash:
//     the login page reports "Bad email or bad password" instead of raising. No Go path ever hashes null.
//   - MessageDigest.getInstance("MD5") sits in a catch of NoSuchAlgorithmException, unreachable because every
//     provider must offer MD5; crypto/md5.Sum cannot fail, so the same branch is absent here.
package suites_test

import (
	"crypto/md5"
	"encoding/hex"
	"regexp"
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/auth"
)

// digestOf is MD5 over the exact bytes given, which is what both Java hashers do.
func digestOf(bytes []byte) string {
	return hex.EncodeToString(md5Sum(bytes))
}

func md5Sum(bytes []byte) []byte {
	sum := md5.Sum(bytes)
	return sum[:]
}

var digestPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func TestCryptReturnsTheMd5DigestOfTheStringsTheMainMethodPrints(t *testing.T) {
	assertText(t, auth.Hash("totovaaumarche"), "0b4975d135e43dacac15f944ba1f5cdd")
	assertText(t, auth.Hash("44828267"), "b44a3787456078448060ad32f7ce4cd8")
	assertCount(t, len(auth.Hash("totovaaumarche")), 32)
	assertCount(t, len(auth.Hash("44828267")), 32)

	// The padding branch of MD5.crypt() writes a leading zero for a byte below 16; both digests above carry
	// padded bytes and bytes above 15, so hex.EncodeToString's zero-padded pairs reproduce it.
	assertText(t, digestOf([]byte("totovaaumarche")), auth.Hash("totovaaumarche"))
	assertText(t, digestOf([]byte("44828267")), auth.Hash("44828267"))
}

func TestCryptReturnsTheDigestOfEveryValueIncludingTheOneTheFixturesStore(t *testing.T) {
	// test/data.yml and conf/initial-data.yml keep 5ebe2294ecd0e0f08eab7690d2a6ee69 for "secret".
	assertText(t, auth.Hash("abc"), "900150983cd24fb0d6963f7d28e17f72")
	assertText(t, auth.Hash("secret"), "5ebe2294ecd0e0f08eab7690d2a6ee69")
	assertText(t, auth.Hash("a"), "0cc175b9c0f1b6a831c399e269772661")
	assertText(t, auth.Hash("Hello World"), "b10a8db164e0754105b7a99be72e3fe5")
	assertText(t, auth.Hash("ZZ"), "dc18d83abfd9f87d396e8fd6b6ac0fe1")
}

func TestCryptAlwaysReturnsThirtyTwoHexCharacters(t *testing.T) {
	for _, value := range []string{"a", "abc", "secret", "totovaaumarche", "44828267"} {
		if !digestPattern.MatchString(auth.Hash(value)) {
			t.Fatalf("not a digest: %q -> %q", value, auth.Hash(value))
		}
	}
}

func TestCryptReturnsTheSameDigestAsPlaySCodec(t *testing.T) {
	// Codec.hexMD5 and MD5.crypt agree, which is what checkPassword() relies on: both hash the bytes of the
	// password and print lowercase hex. auth.Hash is that single digest.
	assertText(t, digestOf([]byte("secret")), auth.Hash("secret"))
	assertText(t, digestOf([]byte("totovaaumarche")), auth.Hash("totovaaumarche"))
	assertText(t, digestOf([]byte("44828267")), auth.Hash("44828267"))
	// Both call String.getBytes(), so the platform charset is applied by both: the JVM default is UTF-8 on
	// JDK 17, which is what Go's []byte of a Go string already is.
	assertText(t, digestOf([]byte("é")), "66ddcd97cfdeabb2f6fb8a999b4bc76f")
	assertText(t, auth.Hash("é"), digestOf([]byte("é")))
}

func TestTheFixtureHashesAreAcceptedByVerify(t *testing.T) {
	h := apptest.New(t)

	bob := mustUser(t, h.Store, "bob@domain.com")
	assertText(t, bob.PasswordHash, auth.Hash("secret"))
	assertText(t, flagText(auth.Verify("secret", bob.PasswordHash)), "true")
	assertText(t, flagText(auth.Verify("Secret", bob.PasswordHash)), "false")

	// The anonymous fixture row carries no hash, so nothing verifies against it - Java raises inside
	// checkPassword() when the stored hash is null.
	anonymous := mustUser(t, h.Store, "anonymous@domain.com")
	assertText(t, anonymous.PasswordHash, "")
	assertText(t, flagText(auth.Verify("secret", anonymous.PasswordHash)), "false")
}

func TestTheEmptyPasswordGuardOfTheJavaHasherIsNotNeededHere(t *testing.T) {
	// MD5.crypt("") raises; auth.Hash hashes the empty string, and a blank password cannot match a stored
	// digest, so the login page refuses it as a wrong password instead of raising.
	assertText(t, auth.Hash(""), "d41d8cd98f00b204e9800998ecf8427e")
	assertText(t, digestOf([]byte{}), auth.Hash(""))
	assertText(t, flagText(auth.Verify("", auth.Hash("secret"))), "false")
	assertText(t, flagText(auth.Verify("", "")), "false")

	// A row whose hash was computed from an empty body would be the only one matching a blank password, and
	// no fixture or signup path writes such a hash: CreateUser and sendPassword() hash a non-empty password.
	assertText(t, flagText(auth.Verify("", auth.Hash(""))), "true")
}
