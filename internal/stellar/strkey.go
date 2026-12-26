package stellar

import (
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	VersionByteAccountID byte = 6 << 3 // 'G' — Ed25519 Stellar Account
	VersionByteContract  byte = 2 << 3 // 'C' — Soroban Smart Contract
)

var (
	ErrInvalidAddress = errors.New("invalid Stellar StrKey address (expected valid G... account or C... contract)")
	ErrInvalidTxHash  = errors.New("invalid Stellar transaction hash (expected 64-character hex string)")
)

// CRC16XModem computes the Stellar StrKey CRC16-XMODEM checksum.
func CRC16XModem(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// EncodeStrKey encodes a 32-byte Ed25519 public key or contract hash into Stellar StrKey format.
func EncodeStrKey(versionByte byte, payload []byte) string {
	buf := make([]byte, 0, 1+len(payload)+2)
	buf = append(buf, versionByte)
	buf = append(buf, payload...)
	crc := CRC16XModem(buf)
	buf = append(buf, byte(crc&0xff), byte(crc>>8))
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)
}

func decodeAndVerifyStrKey(addr string) (byte, []byte, error) {
	if len(addr) != 56 {
		return 0, nil, ErrInvalidAddress
	}
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(addr)
	if err != nil || len(raw) != 35 {
		return 0, nil, ErrInvalidAddress
	}

	version := raw[0]
	payload := raw[1:33]
	expectedCRC := CRC16XModem(raw[:33])
	actualCRC := uint16(raw[33]) | (uint16(raw[34]) << 8)
	if expectedCRC != actualCRC {
		return 0, nil, fmt.Errorf("%w: checksum mismatch", ErrInvalidAddress)
	}
	return version, payload, nil
}

// ValidateAccountID checks whether addr is a checksum-valid Stellar G... Ed25519 public key.
func ValidateAccountID(addr string) error {
	version, _, err := decodeAndVerifyStrKey(strings.TrimSpace(addr))
	if err != nil || version != VersionByteAccountID {
		return ErrInvalidAddress
	}
	return nil
}

// ValidateContractID checks whether addr is a checksum-valid Soroban C... contract address.
func ValidateContractID(addr string) error {
	version, _, err := decodeAndVerifyStrKey(strings.TrimSpace(addr))
	if err != nil || version != VersionByteContract {
		return ErrInvalidAddress
	}
	return nil
}

// ValidateAddress accepts either a checksum-valid Stellar account (G...) or Soroban contract (C...).
func ValidateAddress(addr string) error {
	version, _, err := decodeAndVerifyStrKey(strings.TrimSpace(addr))
	if err != nil {
		return ErrInvalidAddress
	}
	if version != VersionByteAccountID && version != VersionByteContract {
		return ErrInvalidAddress
	}
	return nil
}

// ValidateTxHash checks whether hash is a 64-character hexadecimal Stellar transaction hash.
func ValidateTxHash(hash string) error {
	trimmed := strings.TrimSpace(hash)
	if len(trimmed) != 64 {
		return ErrInvalidTxHash
	}
	if _, err := hex.DecodeString(trimmed); err != nil {
		return ErrInvalidTxHash
	}
	return nil
}
