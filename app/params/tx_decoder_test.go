package params

import (
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	txtypes "github.com/cosmos/cosmos-sdk/types/tx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
)

// canonicalTxRaw returns the well-formed encoding of a minimal TxRaw, plus its parts.
func canonicalTxRaw(t *testing.T) (raw []byte, body []byte, authInfo []byte) {
	t.Helper()

	body, err := (&txtypes.TxBody{Memo: "canonical"}).Marshal()
	require.NoError(t, err)

	authInfo, err = (&txtypes.AuthInfo{Fee: &txtypes.Fee{GasLimit: 200000}}).Marshal()
	require.NoError(t, err)

	raw, err = (&txtypes.TxRaw{
		BodyBytes:     body,
		AuthInfoBytes: authInfo,
		Signatures:    [][]byte{{0x01}, {0x02}},
	}).Marshal()
	require.NoError(t, err)

	return raw, body, authInfo
}

// prependField returns txBytes with an extra length-delimited field prepended. Field
// numbers stay in ascending order, so the SDK's own ADR-027 check does not fire, and
// gogoproto keeps the *last* occurrence -- meaning the original signed bytes are still
// the ones that get unmarshalled.
func prependField(num protowire.Number, value []byte, txBytes []byte) []byte {
	out := protowire.AppendTag(nil, num, protowire.BytesType)
	out = protowire.AppendBytes(out, value)

	return append(out, txBytes...)
}

func TestRejectDuplicateTxRawFields(t *testing.T) {
	raw, body, authInfo := canonicalTxRaw(t)

	t.Run("canonical encoding is accepted", func(t *testing.T) {
		assert.NoError(t, rejectDuplicateTxRawFields(raw))
	})

	t.Run("duplicate body_bytes is rejected", func(t *testing.T) {
		padded := prependField(txRawBodyBytes, make([]byte, 13000), raw)

		err := rejectDuplicateTxRawFields(padded)
		assert.ErrorContains(t, err, "duplicate TxRaw field body_bytes")
	})

	t.Run("duplicate auth_info_bytes is rejected", func(t *testing.T) {
		// keep field order ascending: 1, 2, 2, 3
		padded := prependField(txRawBodyBytes, body,
			prependField(txRawAuthInfoBytes, make([]byte, 13000),
				prependField(txRawAuthInfoBytes, authInfo, nil)))
		padded = append(padded, protowire.AppendBytes(
			protowire.AppendTag(nil, txRawSignatures, protowire.BytesType), []byte{0x01})...)

		err := rejectDuplicateTxRawFields(padded)
		assert.ErrorContains(t, err, "duplicate TxRaw field auth_info_bytes")
	})

	t.Run("repeated signatures are accepted", func(t *testing.T) {
		// TxRaw.signatures is a repeated field, so more than one occurrence is well-formed
		extra, err := (&txtypes.TxRaw{
			BodyBytes:     body,
			AuthInfoBytes: authInfo,
			Signatures:    [][]byte{{0x01}, {0x02}, {0x03}, {0x04}},
		}).Marshal()
		require.NoError(t, err)

		assert.NoError(t, rejectDuplicateTxRawFields(extra))
	})

	t.Run("non-minimal tag varint is rejected", func(t *testing.T) {
		// 0x0a (field 1, bytes) re-encoded as the two-byte varint 0x8a 0x00. Upstream's
		// rejectNonADR027TxRaw only checks the *length prefix* for minimality, not the tag.
		stretched := append([]byte{0x8a, 0x00}, raw[1:]...)

		err := rejectDuplicateTxRawFields(stretched)
		assert.ErrorContains(t, err, "tag varint for TxRaw field 1 is not as short as possible")
	})

	t.Run("maximally stretched tag varint is rejected", func(t *testing.T) {
		tag := []byte{0x8a, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x00}
		stretched := append(append([]byte{}, tag...), raw[1:]...)

		assert.Error(t, rejectDuplicateTxRawFields(stretched))
	})

	t.Run("unknown field is rejected", func(t *testing.T) {
		padded := append(raw, protowire.AppendBytes(
			protowire.AppendTag(nil, 4, protowire.BytesType), []byte{0xff})...)

		err := rejectDuplicateTxRawFields(padded)
		assert.ErrorContains(t, err, "unknown TxRaw field 4")
	})

	t.Run("truncated input is rejected", func(t *testing.T) {
		assert.Error(t, rejectDuplicateTxRawFields(raw[:len(raw)-1]))
	})
}

// TestTxDecoderRejectsMalleatedTx checks the guard is actually wired into the decoder
// the app hands to baseapp.
func TestTxDecoderRejectsMalleatedTx(t *testing.T) {
	txConfig, ok := MakeEncodingConfig().TxConfig.(txConfigWrapper)
	require.True(t, ok, "TxConfig must be wrapped so baseapp gets the guarded decoder")

	raw, _, _ := canonicalTxRaw(t)
	padded := prependField(txRawBodyBytes, make([]byte, 13000), raw)

	_, err := txConfig.TxDecoder()(raw)
	require.NoError(t, err)

	// the same signed body, padded: still ascending, so the SDK decoder accepts it and
	// unmarshals the *signed* body -- this is the gap the guard closes
	decoded, err := txConfig.TxConfig.TxDecoder()(padded)
	require.NoError(t, err)
	require.Equal(t, "canonical", decoded.(sdk.TxWithMemo).GetMemo())

	_, err = txConfig.TxDecoder()(padded)
	assert.ErrorContains(t, err, "duplicate TxRaw field body_bytes")
}
