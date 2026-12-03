package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/releasesecurity"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "keygen" || os.Args[1] == "sign") {
		if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			fmt.Fprintln(os.Stderr, "releasekey: refusing interactive terminal input because it would echo the passphrase; pipe it from a secure prompt or password manager")
			os.Exit(1)
		}
	}
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "releasekey:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 { return errors.New("usage: releasekey <keygen|sign|verify> [flags]") }
	switch args[0] {
	case "keygen": return runKeygen(args[1:], stdin, stdout)
	case "sign": return runSign(args[1:], stdin, stdout)
	case "verify": return runVerify(args[1:], stdout)
	case "manifest": return runManifest(args[1:], stdout)
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, "Agent Hub offline release signing utility\n\nCommands:\n  keygen  Generate one encrypted Ed25519 signing key pair\n  sign    Add one detached signature to a canonical release manifest\n  verify  Verify a complete 2-of-3 release signature set\n  manifest  Hash release files and create canonical manifest JSON")
		return nil
	default: return fmt.Errorf("unknown command %q; use releasekey help", args[0])
	}
}

func runKeygen(args []string, stdin io.Reader, stdout io.Writer) error {
	flags := flag.NewFlagSet("keygen", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	id := flags.String("id", "", "stable key ID")
	privatePath := flags.String("private-out", "", "new encrypted private-key file")
	publicPath := flags.String("public-out", "", "new public-key JSON file")
	passphraseStdin := flags.Bool("passphrase-stdin", false, "read passphrase from stdin without placing it in arguments")
	if err := flags.Parse(args); err != nil { return err }
	if flags.NArg() != 0 || *id == "" || *privatePath == "" || *publicPath == "" || !*passphraseStdin {
		return errors.New("usage: releasekey keygen --id key-a --private-out key-a.private.json --public-out key-a.public.json --passphrase-stdin")
	}
	passphrase, err := readPassphrase(stdin)
	if err != nil { return err }
	defer zero(passphrase)
	trusted, err := releasesecurity.GenerateSigningKey(*id, *privatePath, *publicPath, passphrase)
	if err != nil { return err }
	fmt.Fprintf(stdout, "Created encrypted private key: %s\nCreated public key record: %s\nKey ID: %s\nPublic key: %s\n", *privatePath, *publicPath, trusted.ID, trusted.PublicKey)
	fmt.Fprintln(stdout, "Keep the private-key file offline and separate. Only the public-key record belongs in the application trust configuration.")
	return nil
}

func runSign(args []string, stdin io.Reader, stdout io.Writer) error {
	flags := flag.NewFlagSet("sign", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	manifestPath := flags.String("manifest", "", "canonical manifest JSON")
	keyPath := flags.String("key", "", "encrypted private-key JSON")
	keyringPath := flags.String("keyring", "", "current trusted keyring JSON")
	signaturesPath := flags.String("signatures", "", "detached signature-set JSON output")
	passphraseStdin := flags.Bool("passphrase-stdin", false, "read passphrase from stdin without placing it in arguments")
	if err := flags.Parse(args); err != nil { return err }
	if flags.NArg() != 0 || *manifestPath == "" || *keyPath == "" || *keyringPath == "" || *signaturesPath == "" || !*passphraseStdin {
		return errors.New("usage: releasekey sign --manifest manifest.json --key key-a.private.json --keyring trusted-keys.json --signatures manifest.signatures.json --passphrase-stdin")
	}
	manifestBytes, err := os.ReadFile(*manifestPath); if err != nil { return fmt.Errorf("read manifest: %w", err) }
	keyBytes, err := os.ReadFile(*keyPath); if err != nil { return fmt.Errorf("read encrypted private key: %w", err) }
	keyringBytes, err := os.ReadFile(*keyringPath); if err != nil { return fmt.Errorf("read keyring: %w", err) }
	var keyring releasesecurity.Keyring
	if err := decodeCanonicalJSON(keyringBytes, &keyring); err != nil { return fmt.Errorf("decode keyring: %w", err) }
	var existing []byte
	if data, err := os.ReadFile(*signaturesPath); err == nil { existing = data } else if !os.IsNotExist(err) { return fmt.Errorf("read existing signatures: %w", err) }
	passphrase, err := readPassphrase(stdin); if err != nil { return err }
	defer zero(passphrase)
	keyID, privateKey, err := releasesecurity.LoadSigningPrivateKey(keyBytes, passphrase)
	if err != nil { return err }
	defer zero(privateKey)
	signatures, err := releasesecurity.SignManifest(manifestBytes, existing, keyring, keyID, privateKey)
	if err != nil { return err }
	if err := os.WriteFile(*signaturesPath, append(signatures, '\n'), 0600); err != nil { return fmt.Errorf("write signature set: %w", err) }
	fmt.Fprintf(stdout, "Added signature from %s. Current signatures: %d.\n", keyID, countSignatures(signatures))
	if countSignatures(signatures) < releasesecurity.SignatureThreshold { fmt.Fprintln(stdout, "This is an intermediate signature set; a second distinct trusted key is still required.") } else { fmt.Fprintln(stdout, "Signature threshold reached. Run the verify command before publishing.") }
	return nil
}


func runManifest(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("manifest", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	version := flags.String("version", "", "release version without the leading v")
	channel := flags.String("channel", "", "stable or testing")
	out := flags.String("out", "", "new canonical manifest output file")
	var assets stringListFlag
	flags.Var(&assets, "asset", "release asset in NAME=PATH form; repeat for each file")
	if err := flags.Parse(args); err != nil { return err }
	if flags.NArg() != 0 || *version == "" || *channel == "" || *out == "" || len(assets) == 0 {
		return errors.New("usage: releasekey manifest --version 1.2.3 --channel testing --asset Agent-Hub.exe=bin/Agent-Hub.exe --asset Agent-Hub-installer.exe=bin/Agent-Hub-installer.exe --out release-manifest.json")
	}
	inputs := make([]releasesecurity.AssetFile, 0, len(assets))
	for _, entry := range assets {
		name, path, ok := strings.Cut(entry, "=")
		if !ok || name == "" || path == "" { return fmt.Errorf("invalid --asset %q; expected NAME=PATH", entry) }
		inputs = append(inputs, releasesecurity.AssetFile{Name:name, Path:path})
	}
	manifest, err := releasesecurity.CreateManifest(*version, *channel, inputs, time.Now().UTC())
	if err != nil { return err }
	if err := releasesecurity.WriteNewFile(*out, manifest); err != nil { return fmt.Errorf("write manifest: %w", err) }
	fmt.Fprintf(stdout, "Created canonical %s manifest for version %s with %d assets: %s\n", *channel, *version, len(inputs), *out)
	return nil
}

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ",") }
func (s *stringListFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func runVerify(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	manifestPath := flags.String("manifest", "", "canonical manifest JSON")
	signaturesPath := flags.String("signatures", "", "detached signature-set JSON")
	keyringPath := flags.String("keyring", "", "trusted keyring JSON")
	if err := flags.Parse(args); err != nil { return err }
	if flags.NArg() != 0 || *manifestPath == "" || *signaturesPath == "" || *keyringPath == "" {
		return errors.New("usage: releasekey verify --manifest manifest.json --signatures manifest.signatures.json --keyring trusted-keys.json")
	}
	manifestBytes, err := os.ReadFile(*manifestPath); if err != nil { return fmt.Errorf("read manifest: %w", err) }
	signatureBytes, err := os.ReadFile(*signaturesPath); if err != nil { return fmt.Errorf("read signatures: %w", err) }
	keyringBytes, err := os.ReadFile(*keyringPath); if err != nil { return fmt.Errorf("read keyring: %w", err) }
	var keyring releasesecurity.Keyring
	if err := decodeCanonicalJSON(keyringBytes, &keyring); err != nil { return fmt.Errorf("decode keyring: %w", err) }
	manifest, signers, err := releasesecurity.VerifyManifest(manifestBytes, bytes.TrimSpace(signatureBytes), keyring)
	if err != nil { return err }
	fmt.Fprintf(stdout, "Verified Agent Hub %s (%s).\nValid distinct signers: %s\n", manifest.Version, manifest.Channel, strings.Join(signers, ", "))
	return nil
}

func readPassphrase(stdin io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(stdin, 4097))
	if err != nil { return nil, fmt.Errorf("read passphrase from stdin: %w", err) }
	data = bytes.TrimSuffix(data, []byte("\n"))
	data = bytes.TrimSuffix(data, []byte("\r"))
	if len(data) == 0 || len(data) > 4096 { return nil, errors.New("passphrase stdin must contain 1–4096 bytes") }
	return data, nil
}

func decodeCanonicalJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil { return err }
	if decoder.Decode(new(any)) != io.EOF { return errors.New("trailing JSON data") }
	canonical, err := json.Marshal(target)
	if err != nil { return err }
	if !bytes.Equal(bytes.TrimSpace(data), canonical) { return errors.New("JSON must use canonical compact encoding") }
	return nil
}

func countSignatures(data []byte) int {
	var set struct { Signatures []json.RawMessage `json:"signatures"` }
	if json.Unmarshal(data, &set) != nil { return 0 }
	return len(set.Signatures)
}

func zero(value []byte) { for i := range value { value[i] = 0 } }
