undefined
func TestPBKDF2SHA256MatchesRFC6070StyleVector(t *testing.T) {
	got := fmt.Sprintf("%x", pbkdf2SHA256([]byte("password"), []byte("salt"), 1, 32))
	const want = "120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b"
	if got != want { t.Fatalf("PBKDF2 mismatch: got %s, want %s", got, want) }
}
