package hetzner

// sshwindow.go: the provisioning host key (TW-15ab, BOOT-1-RES;
// specs/relay-v1.7.0.md §10).
//
// The caller makes one ed25519 host key per provision
// (provider.ProvisionOpts.SSHHostKey). Its private half goes into the
// first-boot file, so the new box presents it from its first SSH
// answer; its public half is the only key the log viewer accepts.

import (
	"crypto/ed25519"
	"encoding/pem"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

var errNoHostKey = errors.New("no provisioning host key")

// sshHostKeyForUserData returns the host key as cloud-init's ssh_keys
// wants it: the OpenSSH private key PEM and the authorized_keys line.
// A nil key returns two empty strings (no ssh_keys block, no viewer).
func sshHostKeyForUserData(k ed25519.PrivateKey) (privPEM, pub string, err error) {
	if k == nil {
		return "", "", nil
	}
	if len(k) != ed25519.PrivateKeySize {
		return "", "", errors.New("provisioning host key is not an ed25519 private key")
	}
	block, err := ssh.MarshalPrivateKey(k, "")
	if err != nil {
		return "", "", errors.New("provisioning host key cannot be encoded")
	}
	sp, err := sshHostPublicKey(k)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(block)), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))), nil
}

// sshHostPublicKey is the public half as the SSH library checks it.
func sshHostPublicKey(k ed25519.PrivateKey) (ssh.PublicKey, error) {
	if len(k) != ed25519.PrivateKeySize {
		return nil, errNoHostKey
	}
	pub, ok := k.Public().(ed25519.PublicKey)
	if !ok {
		return nil, errNoHostKey
	}
	return ssh.NewPublicKey(pub)
}
