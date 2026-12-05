package storage

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/klauspost/compress/zstd"

	"server/model"
)

// TransferFormat identifies the external carrier format of a player save transfer.
type TransferFormat string

const (
	TransferFormatASCII TransferFormat = "ascii" // AGF2:<crc8hex>:<base85>
	TransferFormatFile  TransferFormat = "file"  // .agfsave binary
)

const (
	transferMagic            = "AGF2"
	transferASCIIPrefix      = "AGF2:"
	transferFormatVersion    = 2
	transferInnerSchemaVerV1 = 1
	transferInnerSchemaVerV2 = 2
	transferCompFlate        = 1
	transferCompZstd         = 2
	transferHeaderBytes      = 10       // 4B magic + 1B version + 1B comp + 4B crc32
	transferMaxEncodedBytes  = 16 << 20 // 16 MiB input limit
	transferMaxRawBytes      = 32 << 20 // 32 MiB decompressed Zip-Bomb limit
	transferMaxSoACount      = 1_000_000

	// Chat-safe 85-character alphabet (no whitespace, ':', '"', '\'', '\\', '<', '>', '/', ',', '`').
	transferBase85Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz!#$%&()*+-.;=?@[]^_{|}~"
)

var (
	// ErrSaveTransferInvalid indicates malformed magic, prefix, encoding, or checksum mismatch.
	ErrSaveTransferInvalid = errors.New("invalid save transfer payload")
	// ErrSaveTransferTooLarge indicates the carrier or decompressed payload exceeds safety limits.
	ErrSaveTransferTooLarge = errors.New("save transfer payload exceeds size limit")

	base85DecodeLUT [256]int8

	transferZstdEncOnce sync.Once
	transferZstdEnc     *zstd.Encoder
	transferZstdEncErr  error
)

func init() {
	for i := range base85DecodeLUT {
		base85DecodeLUT[i] = -1
	}
	if len(transferBase85Alphabet) != 85 {
		panic("transferBase85Alphabet must be 85 characters")
	}
	for i := 0; i < len(transferBase85Alphabet); i++ {
		c := transferBase85Alphabet[i]
		if base85DecodeLUT[c] >= 0 {
			panic("duplicate char in transferBase85Alphabet")
		}
		base85DecodeLUT[c] = int8(i)
	}
}

// TransferSummary summarizes a player save bundle for export, preview, and import.
type TransferSummary struct {
	SourceUID        int32   `json:"sourceUid"`
	Nickname         string  `json:"nickname"`
	Level            int32   `json:"level"`
	Gold             int64   `json:"gold"`
	Diamond          int32   `json:"diamond"`
	VDiamond         int32   `json:"vDiamond"`
	ArmorGirlCount   int     `json:"armorGirlCount"`
	EquipCount       int     `json:"equipCount"`
	ItemCount        int     `json:"itemCount"`
	ModuleCount      int     `json:"moduleCount"`
	Format           string  `json:"format"`
	FormatVersion    int     `json:"formatVersion"`
	RawBytes         int     `json:"rawBytes"`
	CompressedBytes  int     `json:"compressedBytes"`
	EncodedChars     int     `json:"encodedChars"`
	EncodedBytes     int     `json:"encodedBytes"`
	CompressionRatio float64 `json:"compressionRatio"`
}

// TransferExportResult carries the exported save text/binary and summary.
type TransferExportResult struct {
	Summary TransferSummary `json:"summary"`
	Code    string          `json:"code,omitempty"`
	Binary  []byte          `json:"binary,omitempty"`
}

// TransferPreviewResult carries a read-only parsed summary and advisory warnings.
type TransferPreviewResult struct {
	Valid    bool            `json:"valid"`
	Summary  TransferSummary `json:"summary"`
	Warnings []string        `json:"warnings,omitempty"`
}

// TransferImportResult carries the post-import summary and backup location.
type TransferImportResult struct {
	TargetUID     int32           `json:"targetUid"`
	TargetAccount string          `json:"targetAccount"`
	Summary       TransferSummary `json:"summary"`
	BackupPath    string          `json:"backupPath"`
	Warnings      []string        `json:"warnings,omitempty"`
}

// transferBundle is the normalized, credential-free per-player snapshot inside AGF2.
type transferBundle struct {
	SourceUID     int32
	SourceGuildID int32
	Nickname      string
	Equips        []*model.PlayerEquip
	ArmorGirls    []*model.ArmorGirl
	Shard         *storeSnapshot
	ModuleCount   int
}

// crc8 calculates standard CRC-8/ATM (poly 0x07) for outer text framing.
func transferCRC8(data []byte) byte {
	var crc byte
	for _, b := range data {
		crc ^= b
		for i := 0; i < 8; i++ {
			if crc&0x80 != 0 {
				crc = (crc << 1) ^ 0x07
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

func encodeBase85(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	full := len(data) / 4
	rem := len(data) % 4
	outLen := full * 5
	if rem > 0 {
		outLen += rem + 1
	}
	out := make([]byte, 0, outLen)
	for i := 0; i+4 <= len(data); i += 4 {
		v := uint32(data[i])<<24 | uint32(data[i+1])<<16 | uint32(data[i+2])<<8 | uint32(data[i+3])
		var chars [5]byte
		for j := 4; j >= 0; j-- {
			chars[j] = transferBase85Alphabet[v%85]
			v /= 85
		}
		out = append(out, chars[:]...)
	}
	if rem > 0 {
		var v uint32
		base := full * 4
		for i := 0; i < rem; i++ {
			v |= uint32(data[base+i]) << uint(8*(3-i))
		}
		var chars [5]byte
		for j := 4; j >= 0; j-- {
			chars[j] = transferBase85Alphabet[v%85]
			v /= 85
		}
		out = append(out, chars[:rem+1]...)
	}
	return string(out)
}

func decodeBase85(s string) ([]byte, error) {
	if s == "" {
		return nil, fmt.Errorf("%w: empty base85 payload", ErrSaveTransferInvalid)
	}
	full := len(s) / 5
	rem := len(s) % 5
	if rem == 1 {
		return nil, fmt.Errorf("%w: invalid base85 length", ErrSaveTransferInvalid)
	}
	outLen := full * 4
	if rem > 0 {
		outLen += rem - 1
	}
	out := make([]byte, 0, outLen)
	for i := 0; i < full*5; i += 5 {
		var v uint64
		for j := 0; j < 5; j++ {
			d := base85DecodeLUT[s[i+j]]
			if d < 0 {
				return nil, fmt.Errorf("%w: invalid base85 character %q", ErrSaveTransferInvalid, s[i+j])
			}
			v = v*85 + uint64(d)
		}
		if v > 0xFFFFFFFF {
			return nil, fmt.Errorf("%w: base85 block overflow", ErrSaveTransferInvalid)
		}
		u := uint32(v)
		out = append(out, byte(u>>24), byte(u>>16), byte(u>>8), byte(u))
	}
	if rem > 0 {
		var v uint64
		base := full * 5
		for j := 0; j < rem; j++ {
			d := base85DecodeLUT[s[base+j]]
			if d < 0 {
				return nil, fmt.Errorf("%w: invalid base85 character %q", ErrSaveTransferInvalid, s[base+j])
			}
			v = v*85 + uint64(d)
		}
		for j := rem; j < 5; j++ {
			v = v*85 + 84
		}
		if v > 0xFFFFFFFF {
			return nil, fmt.Errorf("%w: base85 tail overflow", ErrSaveTransferInvalid)
		}
		u := uint32(v)
		for i := 0; i < rem-1; i++ {
			out = append(out, byte(u>>uint(8*(3-i))))
		}
	}
	return out, nil
}

func compressTransferFlate(src []byte) ([]byte, error) {
	var compBuf bytes.Buffer
	fw, err := flate.NewWriter(&compBuf, flate.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := fw.Write(src); err != nil {
		_ = fw.Close()
		return nil, err
	}
	if err := fw.Close(); err != nil {
		return nil, err
	}
	return compBuf.Bytes(), nil
}

func compressTransferZstd(src []byte) ([]byte, error) {
	transferZstdEncOnce.Do(func() {
		transferZstdEnc, transferZstdEncErr = zstd.NewWriter(
			nil,
			zstd.WithEncoderLevel(zstd.SpeedBestCompression),
			zstd.WithEncoderCRC(false),
			zstd.WithWindowSize(1<<20),
		)
	})
	if transferZstdEncErr != nil {
		return nil, transferZstdEncErr
	}
	return transferZstdEnc.EncodeAll(src, make([]byte, 0, len(src)/4+64)), nil
}

func decompressTransferFlate(src []byte) ([]byte, error) {
	fr := flate.NewReader(bytes.NewReader(src))
	defer fr.Close()
	limited := io.LimitReader(fr, transferMaxRawBytes+1)
	inner, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("%w: deflate decode failed: %v", ErrSaveTransferInvalid, err)
	}
	if len(inner) > transferMaxRawBytes {
		return nil, fmt.Errorf("%w: decompressed payload exceeds %d bytes", ErrSaveTransferTooLarge, transferMaxRawBytes)
	}
	return inner, nil
}

func decompressTransferZstd(src []byte) ([]byte, error) {
	zr, err := zstd.NewReader(
		bytes.NewReader(src),
		zstd.WithDecoderConcurrency(1),
		zstd.WithDecoderMaxWindow(transferMaxRawBytes),
		zstd.WithDecoderMaxMemory(transferMaxRawBytes*2),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: zstd reader init failed: %v", ErrSaveTransferInvalid, err)
	}
	defer zr.Close()
	limited := io.LimitReader(zr, transferMaxRawBytes+1)
	inner, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("%w: zstd decode failed: %v", ErrSaveTransferInvalid, err)
	}
	if len(inner) > transferMaxRawBytes {
		return nil, fmt.Errorf("%w: decompressed payload exceeds %d bytes", ErrSaveTransferTooLarge, transferMaxRawBytes)
	}
	return inner, nil
}

// encodeTransferBundle encodes a transferBundle into the requested carrier format using v2 Zstd + compact packing.
func encodeTransferBundle(bundle *transferBundle, format TransferFormat) (*TransferExportResult, error) {
	return encodeTransferBundleWithOptions(bundle, format, transferCompZstd, transferInnerSchemaVerV2)
}

// encodeTransferBundleWithOptions allows internal tests to construct legacy v1/flate payloads for compatibility verification.
func encodeTransferBundleWithOptions(bundle *transferBundle, format TransferFormat, compFlag, schemaVer byte) (*TransferExportResult, error) {
	if bundle == nil {
		return nil, fmt.Errorf("%w: nil bundle", ErrSaveTransferInvalid)
	}
	if format == "" {
		format = TransferFormatASCII
	}
	if format != TransferFormatASCII && format != TransferFormatFile {
		return nil, fmt.Errorf("%w: unsupported format %q", ErrSaveTransferInvalid, format)
	}

	var (
		inner    []byte
		modCount int
		err      error
	)
	switch schemaVer {
	case transferInnerSchemaVerV1:
		inner, modCount, err = encodeInnerPayloadV1(bundle)
	case transferInnerSchemaVerV2:
		inner, modCount, err = encodeInnerPayloadV2(bundle)
	default:
		return nil, fmt.Errorf("%w: unsupported inner schema version %d", ErrSaveTransferInvalid, schemaVer)
	}
	if err != nil {
		return nil, err
	}
	bundle.ModuleCount = modCount

	var compBytes []byte
	switch compFlag {
	case transferCompFlate:
		compBytes, err = compressTransferFlate(inner)
	case transferCompZstd:
		compBytes, err = compressTransferZstd(inner)
	default:
		return nil, fmt.Errorf("%w: unsupported compression flag %d", ErrSaveTransferInvalid, compFlag)
	}
	if err != nil {
		return nil, err
	}

	container := make([]byte, transferHeaderBytes+len(compBytes))
	copy(container[0:4], transferMagic)
	container[4] = transferFormatVersion
	container[5] = compFlag
	binary.BigEndian.PutUint32(container[6:10], crc32.ChecksumIEEE(inner))
	copy(container[10:], compBytes)

	summary := buildTransferSummary(bundle, format, len(inner), len(container), 0, len(container))
	res := &TransferExportResult{Summary: summary}

	switch format {
	case TransferFormatFile:
		res.Binary = container
	case TransferFormatASCII:
		crcHex := fmt.Sprintf("%02x", transferCRC8(container))
		code := transferASCIIPrefix + crcHex + ":" + encodeBase85(container)
		res.Code = code
		res.Summary.EncodedChars = len([]rune(code))
		res.Summary.EncodedBytes = len(code)
	}
	if res.Summary.RawBytes > 0 {
		res.Summary.CompressionRatio = float64(res.Summary.EncodedBytes) / float64(res.Summary.RawBytes)
	}
	return res, nil
}

// decodeTransferBundle parses raw carrier bytes (file or AGF2:), verifies checksums
// and Zip-Bomb limits, and decodes the full transferBundle (supporting both comp=1 flate and comp=2 zstd).
func decodeTransferBundle(raw []byte) (*transferBundle, TransferSummary, []string, error) {
	if len(raw) == 0 {
		return nil, TransferSummary{}, nil, fmt.Errorf("%w: empty transfer payload", ErrSaveTransferInvalid)
	}
	if len(raw) > transferMaxEncodedBytes {
		return nil, TransferSummary{}, nil, fmt.Errorf("%w: input %d bytes exceeds limit %d", ErrSaveTransferTooLarge, len(raw), transferMaxEncodedBytes)
	}

	var (
		format       TransferFormat
		container    []byte
		encodedChars int
		encodedBytes int
		err          error
	)

	// Detect raw binary .agfsave container first so whitespace stripping never corrupts binary bytes.
	if len(raw) >= transferHeaderBytes && string(raw[:4]) == transferMagic && raw[4] == transferFormatVersion {
		format = TransferFormatFile
		container = raw
		encodedBytes = len(raw)
	} else {
		cleaned := stripAllWhitespace(string(raw))
		encodedBytes = len(cleaned)
		encodedChars = len([]rune(cleaned))
		switch {
		case strings.HasPrefix(cleaned, transferASCIIPrefix):
			format = TransferFormatASCII
			container, err = parseFramedText(cleaned[len(transferASCIIPrefix):], decodeBase85)
		default:
			if strings.HasPrefix(cleaned, transferMagic) && len(cleaned) >= 5 {
				return nil, TransferSummary{}, nil, fmt.Errorf("%w: unsupported container header or version", ErrSaveTransferInvalid)
			}
			return nil, TransferSummary{}, nil, fmt.Errorf("%w: unrecognized save transfer format", ErrSaveTransferInvalid)
		}
		if err != nil {
			return nil, TransferSummary{}, nil, err
		}
	}

	if len(container) < transferHeaderBytes {
		return nil, TransferSummary{}, nil, fmt.Errorf("%w: truncated container header", ErrSaveTransferInvalid)
	}
	if string(container[0:4]) != transferMagic {
		return nil, TransferSummary{}, nil, fmt.Errorf("%w: bad magic", ErrSaveTransferInvalid)
	}
	if container[4] != transferFormatVersion {
		return nil, TransferSummary{}, nil, fmt.Errorf("%w: unsupported format version %d", ErrSaveTransferInvalid, container[4])
	}
	wantCRC := binary.BigEndian.Uint32(container[6:10])

	var inner []byte
	switch container[5] {
	case transferCompFlate:
		inner, err = decompressTransferFlate(container[10:])
	case transferCompZstd:
		inner, err = decompressTransferZstd(container[10:])
	default:
		return nil, TransferSummary{}, nil, fmt.Errorf("%w: unsupported compression flag %d", ErrSaveTransferInvalid, container[5])
	}
	if err != nil {
		return nil, TransferSummary{}, nil, err
	}
	if crc32.ChecksumIEEE(inner) != wantCRC {
		return nil, TransferSummary{}, nil, fmt.Errorf("%w: crc32 mismatch", ErrSaveTransferInvalid)
	}

	bundle, err := decodeInnerPayload(inner)
	if err != nil {
		return nil, TransferSummary{}, nil, err
	}

	summary := buildTransferSummary(bundle, format, len(inner), len(container), encodedChars, encodedBytes)
	if summary.RawBytes > 0 {
		summary.CompressionRatio = float64(summary.EncodedBytes) / float64(summary.RawBytes)
	}

	var warnings []string
	if bundle.SourceUID <= 0 {
		warnings = append(warnings, "源存档缺少有效 UID")
	}
	return bundle, summary, warnings, nil
}

func stripAllWhitespace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func parseFramedText(rest string, decodeBody func(string) ([]byte, error)) ([]byte, error) {
	colon := strings.IndexByte(rest, ':')
	if colon != 2 {
		return nil, fmt.Errorf("%w: invalid crc8 prefix", ErrSaveTransferInvalid)
	}
	crcHex := rest[:2]
	body := rest[3:]
	crcVal, err := strconv.ParseUint(crcHex, 16, 8)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid crc8 hex", ErrSaveTransferInvalid)
	}
	data, err := decodeBody(body)
	if err != nil {
		return nil, err
	}
	if transferCRC8(data) != byte(crcVal) {
		return nil, fmt.Errorf("%w: crc8 mismatch", ErrSaveTransferInvalid)
	}
	return data, nil
}

func buildTransferSummary(bundle *transferBundle, format TransferFormat, rawBytes, compBytes, encodedChars, encodedBytes int) TransferSummary {
	summary := TransferSummary{
		SourceUID:       bundle.SourceUID,
		Nickname:        bundle.Nickname,
		ArmorGirlCount:  len(bundle.ArmorGirls),
		EquipCount:      len(bundle.Equips),
		ModuleCount:     bundle.ModuleCount,
		Format:          string(format),
		FormatVersion:   transferFormatVersion,
		RawBytes:        rawBytes,
		CompressedBytes: compBytes,
		EncodedChars:    encodedChars,
		EncodedBytes:    encodedBytes,
	}
	if bundle.Shard != nil {
		if p := bundle.Shard.Players[bundle.SourceUID]; p != nil {
			summary.Level = p.Level
			summary.Gold = p.Gold
			summary.Diamond = p.Diamond
			summary.VDiamond = p.VDiamond
			if summary.Nickname == "" {
				summary.Nickname = p.Name
			}
		}
		for _, it := range bundle.Shard.PlayerItems[bundle.SourceUID] {
			if it != nil && it.ID > 0 && it.Count > 0 {
				summary.ItemCount++
			}
		}
	}
	return summary
}

// ============================================================================
// Inner Binary Serialization (Header + Equips SoA + ArmorGirls SoA + kv_docs)
// ============================================================================

func encodeInnerPayloadV1(bundle *transferBundle) ([]byte, int, error) {
	var buf bytes.Buffer
	buf.WriteByte(transferInnerSchemaVerV1)
	writeUvarint(&buf, uint64(uint32(bundle.SourceUID)))
	writeUvarint(&buf, uint64(uint32(bundle.SourceGuildID)))
	writeString(&buf, bundle.Nickname)

	encodeEquipsSoA(&buf, bundle.Equips)
	encodeArmorGirlsSoA(&buf, bundle.ArmorGirls)

	domainMap, modCount, err := encodeOtherDomainsJSON(bundle.Shard, bundle.SourceUID, len(bundle.Equips) > 0, len(bundle.ArmorGirls) > 0)
	if err != nil {
		return nil, 0, err
	}
	writeBytes(&buf, domainMap)
	return buf.Bytes(), modCount, nil
}

func encodeInnerPayloadV2(bundle *transferBundle) ([]byte, int, error) {
	var buf bytes.Buffer
	buf.WriteByte(transferInnerSchemaVerV2)
	writeUvarint(&buf, uint64(uint32(bundle.SourceUID)))
	writeUvarint(&buf, uint64(uint32(bundle.SourceGuildID)))
	writeString(&buf, bundle.Nickname)

	encodeEquipsSoAV2(&buf, bundle.Equips)
	encodeArmorGirlsSoAV2(&buf, bundle.ArmorGirls)

	domainMap, modCount, err := encodeOtherDomainsJSON(bundle.Shard, bundle.SourceUID, len(bundle.Equips) > 0, len(bundle.ArmorGirls) > 0)
	if err != nil {
		return nil, 0, err
	}
	writeBytes(&buf, domainMap)
	return buf.Bytes(), modCount, nil
}

func decodeInnerPayload(data []byte) (*transferBundle, error) {
	r := &binReader{data: data}
	ver, err := r.readByte()
	if err != nil || (ver != transferInnerSchemaVerV1 && ver != transferInnerSchemaVerV2) {
		return nil, fmt.Errorf("%w: unsupported inner schema version", ErrSaveTransferInvalid)
	}
	srcUID, err := r.readUvarint()
	if err != nil {
		return nil, err
	}
	srcGuildID, err := r.readUvarint()
	if err != nil {
		return nil, err
	}
	nickname, err := r.readString()
	if err != nil {
		return nil, err
	}
	var (
		equips []*model.PlayerEquip
		girls  []*model.ArmorGirl
	)
	if ver == transferInnerSchemaVerV1 {
		equips, err = decodeEquipsSoA(r)
		if err != nil {
			return nil, err
		}
		girls, err = decodeArmorGirlsSoA(r)
		if err != nil {
			return nil, err
		}
	} else {
		equips, err = decodeEquipsSoAV2(r)
		if err != nil {
			return nil, err
		}
		girls, err = decodeArmorGirlsSoAV2(r)
		if err != nil {
			return nil, err
		}
	}
	domainJSON, err := r.readBytes()
	if err != nil {
		return nil, err
	}
	if r.remaining() != 0 {
		return nil, fmt.Errorf("%w: trailing bytes in inner payload", ErrSaveTransferInvalid)
	}

	shard := &storeSnapshot{}
	if len(domainJSON) > 0 {
		if err := json.Unmarshal(domainJSON, shard); err != nil {
			return nil, fmt.Errorf("%w: decode lightweight domains: %v", ErrSaveTransferInvalid, err)
		}
	}
	sourceUID := int32(srcUID)
	if len(equips) > 0 {
		if shard.PlayerEquips == nil {
			shard.PlayerEquips = make(map[int32][]*model.PlayerEquip, 1)
		}
		shard.PlayerEquips[sourceUID] = equips
	}
	if len(girls) > 0 {
		if shard.PlayerArmorGirls == nil {
			shard.PlayerArmorGirls = make(map[int32][]*model.ArmorGirl, 1)
		}
		shard.PlayerArmorGirls[sourceUID] = girls
	}

	modCount := countNonEmptyDomains(shard, len(equips) > 0, len(girls) > 0)
	return &transferBundle{
		SourceUID:     sourceUID,
		SourceGuildID: int32(srcGuildID),
		Nickname:      nickname,
		Equips:        equips,
		ArmorGirls:    girls,
		Shard:         shard,
		ModuleCount:   modCount,
	}, nil
}

// ============================================================================
// Equips SoA + Varint/ZigZag + Delta
// ============================================================================

func encodeEquipsSoA(buf *bytes.Buffer, equips []*model.PlayerEquip) {
	valid := make([]*model.PlayerEquip, 0, len(equips))
	for _, e := range equips {
		if e != nil {
			valid = append(valid, e)
		}
	}
	writeUvarint(buf, uint64(len(valid)))
	if len(valid) == 0 {
		return
	}

	writeDeltaInt32Col(buf, len(valid), func(i int) int32 { return valid[i].ID })
	writeDeltaInt32Col(buf, len(valid), func(i int) int32 { return valid[i].TableID })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].AgID })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Enhanced })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Exp })
	writeDeltaInt32Col(buf, len(valid), func(i int) int32 { return valid[i].SuitID })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Quality })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].ExtraQuality })
	writeDeltaInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Time })
	for _, e := range valid {
		writeBoolByte(buf, e.IsLock)
	}
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Mark })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Element })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Career })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].AwakeAttr })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].AwakeLevel })

	var mains []*model.EquipSubAttr
	for _, e := range valid {
		has := e.MainAttrs != nil
		writeBoolByte(buf, has)
		if has {
			mains = append(mains, e.MainAttrs)
		}
	}
	if len(mains) > 0 {
		writeZigZagInt32Col(buf, len(mains), func(i int) int32 { return mains[i].PropEnum })
		writeDeltaInt32Col(buf, len(mains), func(i int) int32 { return mains[i].PropID })
		writeZigZagInt32Col(buf, len(mains), func(i int) int32 { return mains[i].Intensify })
		writeZigZagInt32Col(buf, len(mains), func(i int) int32 { return mains[i].Value })
		writeZigZagInt32Col(buf, len(mains), func(i int) int32 { return mains[i].No })
		for _, m := range mains {
			writeBoolByte(buf, m.Lock)
		}
	}

	var extras []model.EquipSubAttr
	for _, e := range valid {
		writeUvarint(buf, uint64(len(e.ExtraAttrs)))
		extras = append(extras, e.ExtraAttrs...)
	}
	if len(extras) > 0 {
		writeZigZagInt32Col(buf, len(extras), func(i int) int32 { return extras[i].PropEnum })
		writeDeltaInt32Col(buf, len(extras), func(i int) int32 { return extras[i].PropID })
		writeZigZagInt32Col(buf, len(extras), func(i int) int32 { return extras[i].Intensify })
		writeZigZagInt32Col(buf, len(extras), func(i int) int32 { return extras[i].Value })
		writeZigZagInt32Col(buf, len(extras), func(i int) int32 { return extras[i].No })
		for _, x := range extras {
			writeBoolByte(buf, x.Lock)
		}
	}
}

func decodeEquipsSoA(r *binReader) ([]*model.PlayerEquip, error) {
	n, err := r.readBoundedCount(1, transferMaxSoACount)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	out := make([]*model.PlayerEquip, n)
	for i := 0; i < n; i++ {
		out[i] = &model.PlayerEquip{}
	}

	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].ID = v }); err != nil {
		return nil, err
	}
	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].TableID = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].AgID = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].Enhanced = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].Exp = v }); err != nil {
		return nil, err
	}
	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].SuitID = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].Quality = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].ExtraQuality = v }); err != nil {
		return nil, err
	}
	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].Time = v }); err != nil {
		return nil, err
	}
	for i := 0; i < n; i++ {
		b, err := r.readBoolByte()
		if err != nil {
			return nil, err
		}
		out[i].IsLock = b
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].Mark = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].Element = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].Career = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].AwakeAttr = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].AwakeLevel = v }); err != nil {
		return nil, err
	}

	var mains []*model.EquipSubAttr
	for i := 0; i < n; i++ {
		has, err := r.readBoolByte()
		if err != nil {
			return nil, err
		}
		if has {
			ma := &model.EquipSubAttr{}
			out[i].MainAttrs = ma
			mains = append(mains, ma)
		}
	}
	if len(mains) > 0 {
		if err := readZigZagInt32Col(r, len(mains), func(i int, v int32) { mains[i].PropEnum = v }); err != nil {
			return nil, err
		}
		if err := readDeltaInt32Col(r, len(mains), func(i int, v int32) { mains[i].PropID = v }); err != nil {
			return nil, err
		}
		if err := readZigZagInt32Col(r, len(mains), func(i int, v int32) { mains[i].Intensify = v }); err != nil {
			return nil, err
		}
		if err := readZigZagInt32Col(r, len(mains), func(i int, v int32) { mains[i].Value = v }); err != nil {
			return nil, err
		}
		if err := readZigZagInt32Col(r, len(mains), func(i int, v int32) { mains[i].No = v }); err != nil {
			return nil, err
		}
		for i := range mains {
			b, err := r.readBoolByte()
			if err != nil {
				return nil, err
			}
			mains[i].Lock = b
		}
	}

	extraCounts := make([]int, n)
	totalExtras := 0
	for i := 0; i < n; i++ {
		cnt, err := r.readBoundedCount(1, 64)
		if err != nil {
			return nil, err
		}
		extraCounts[i] = cnt
		totalExtras += cnt
		if totalExtras > transferMaxSoACount {
			return nil, fmt.Errorf("%w: extra attrs exceed limit", ErrSaveTransferInvalid)
		}
	}
	if totalExtras > 0 {
		extras := make([]model.EquipSubAttr, totalExtras)
		if err := readZigZagInt32Col(r, totalExtras, func(i int, v int32) { extras[i].PropEnum = v }); err != nil {
			return nil, err
		}
		if err := readDeltaInt32Col(r, totalExtras, func(i int, v int32) { extras[i].PropID = v }); err != nil {
			return nil, err
		}
		if err := readZigZagInt32Col(r, totalExtras, func(i int, v int32) { extras[i].Intensify = v }); err != nil {
			return nil, err
		}
		if err := readZigZagInt32Col(r, totalExtras, func(i int, v int32) { extras[i].Value = v }); err != nil {
			return nil, err
		}
		if err := readZigZagInt32Col(r, totalExtras, func(i int, v int32) { extras[i].No = v }); err != nil {
			return nil, err
		}
		for i := 0; i < totalExtras; i++ {
			b, err := r.readBoolByte()
			if err != nil {
				return nil, err
			}
			extras[i].Lock = b
		}
		offset := 0
		for i := 0; i < n; i++ {
			c := extraCounts[i]
			if c > 0 {
				out[i].ExtraAttrs = make([]model.EquipSubAttr, c)
				copy(out[i].ExtraAttrs, extras[offset:offset+c])
				offset += c
			}
		}
	}
	return out, nil
}

// ============================================================================
// ArmorGirls SoA + Varint/ZigZag + Delta
// ============================================================================

func encodeArmorGirlsSoA(buf *bytes.Buffer, girls []*model.ArmorGirl) {
	valid := make([]*model.ArmorGirl, 0, len(girls))
	for _, g := range girls {
		if g != nil {
			valid = append(valid, g)
		}
	}
	writeUvarint(buf, uint64(len(valid)))
	if len(valid) == 0 {
		return
	}

	writeDeltaInt32Col(buf, len(valid), func(i int) int32 { return valid[i].GUID })
	writeDeltaInt32Col(buf, len(valid), func(i int) int32 { return valid[i].TableID })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Star })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Level })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].CurExp })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].AwakeLevel })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Rank })
	writeDeltaInt32Col(buf, len(valid), func(i int) int32 { return valid[i].FashionID })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].Favorability })
	for _, g := range valid {
		writeBoolByte(buf, g.IsLock)
	}
	for _, g := range valid {
		writeUvarint(buf, zigZag64(g.FavorTime))
	}
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].FavorType })
	writeZigZagInt32Col(buf, len(valid), func(i int) int32 { return valid[i].SuperCatBallId })

	// Skills SoA
	var skills []*model.ArmorGirlSkill
	for _, g := range valid {
		cnt := 0
		for _, sk := range g.Skills {
			if sk != nil {
				cnt++
			}
		}
		writeUvarint(buf, uint64(cnt))
		for _, sk := range g.Skills {
			if sk != nil {
				skills = append(skills, sk)
			}
		}
	}
	if len(skills) > 0 {
		writeDeltaInt32Col(buf, len(skills), func(i int) int32 { return skills[i].ID })
		writeZigZagInt32Col(buf, len(skills), func(i int) int32 { return skills[i].Level })
	}

	// Equips slots
	for _, g := range valid {
		if g.Equips == nil {
			writeUvarint(buf, 0)
			continue
		}
		// Encode len+1 so nil (0) vs empty non-nil []int32{} (1) vs 6 slots (7) are distinct.
		writeUvarint(buf, uint64(len(g.Equips)+1))
		for _, eid := range g.Equips {
			writeUvarint(buf, zigZag32(eid))
		}
	}

	// FavorRemouldAttrs
	var fprops []*model.FavorProp
	for _, g := range valid {
		cnt := 0
		for _, fp := range g.FavorRemouldAttrs {
			if fp != nil {
				cnt++
			}
		}
		writeUvarint(buf, uint64(cnt))
		for _, fp := range g.FavorRemouldAttrs {
			if fp != nil {
				fprops = append(fprops, fp)
			}
		}
	}
	if len(fprops) > 0 {
		writeZigZagInt32Col(buf, len(fprops), func(i int) int32 { return fprops[i].Index })
		for _, fp := range fprops {
			writeUvarint(buf, uint64(len(fp.TableID)))
			for _, tid := range fp.TableID {
				writeUvarint(buf, zigZag32(tid))
			}
			writeUvarint(buf, uint64(len(fp.IsLock)))
			for _, lk := range fp.IsLock {
				writeBoolByte(buf, lk)
			}
		}
	}
}

func decodeArmorGirlsSoA(r *binReader) ([]*model.ArmorGirl, error) {
	n, err := r.readBoundedCount(1, transferMaxSoACount)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	out := make([]*model.ArmorGirl, n)
	for i := 0; i < n; i++ {
		out[i] = &model.ArmorGirl{}
	}

	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].GUID = v }); err != nil {
		return nil, err
	}
	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].TableID = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].Star = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].Level = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].CurExp = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].AwakeLevel = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].Rank = v }); err != nil {
		return nil, err
	}
	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].FashionID = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].Favorability = v }); err != nil {
		return nil, err
	}
	for i := 0; i < n; i++ {
		b, err := r.readBoolByte()
		if err != nil {
			return nil, err
		}
		out[i].IsLock = b
	}
	for i := 0; i < n; i++ {
		u, err := r.readUvarint()
		if err != nil {
			return nil, err
		}
		out[i].FavorTime = unZigZag64(u)
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].FavorType = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].SuperCatBallId = v }); err != nil {
		return nil, err
	}

	// Skills SoA
	skillCounts := make([]int, n)
	totalSkills := 0
	for i := 0; i < n; i++ {
		cnt, err := r.readBoundedCount(1, 32)
		if err != nil {
			return nil, err
		}
		skillCounts[i] = cnt
		totalSkills += cnt
		if totalSkills > transferMaxSoACount {
			return nil, fmt.Errorf("%w: skills exceed limit", ErrSaveTransferInvalid)
		}
	}
	if totalSkills > 0 {
		skills := make([]*model.ArmorGirlSkill, totalSkills)
		for i := range skills {
			skills[i] = &model.ArmorGirlSkill{}
		}
		if err := readDeltaInt32Col(r, totalSkills, func(i int, v int32) { skills[i].ID = v }); err != nil {
			return nil, err
		}
		if err := readZigZagInt32Col(r, totalSkills, func(i int, v int32) { skills[i].Level = v }); err != nil {
			return nil, err
		}
		offset := 0
		for i := 0; i < n; i++ {
			c := skillCounts[i]
			if c > 0 {
				out[i].Skills = skills[offset : offset+c]
				offset += c
			}
		}
	}

	// Equips slots
	for i := 0; i < n; i++ {
		tag, err := r.readUvarint()
		if err != nil {
			return nil, err
		}
		if tag == 0 {
			continue
		}
		slotLen := int(tag - 1)
		if slotLen > 32 || slotLen > r.remaining() {
			return nil, fmt.Errorf("%w: invalid equip slot count %d", ErrSaveTransferInvalid, slotLen)
		}
		slots := make([]int32, slotLen)
		for j := 0; j < slotLen; j++ {
			u, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			slots[j] = unZigZag32(u)
		}
		out[i].Equips = slots
	}

	// FavorRemouldAttrs
	favorCounts := make([]int, n)
	totalFavors := 0
	for i := 0; i < n; i++ {
		cnt, err := r.readBoundedCount(1, 32)
		if err != nil {
			return nil, err
		}
		favorCounts[i] = cnt
		totalFavors += cnt
		if totalFavors > transferMaxSoACount {
			return nil, fmt.Errorf("%w: favor props exceed limit", ErrSaveTransferInvalid)
		}
	}
	if totalFavors > 0 {
		fprops := make([]*model.FavorProp, totalFavors)
		for i := range fprops {
			fprops[i] = &model.FavorProp{}
		}
		if err := readZigZagInt32Col(r, totalFavors, func(i int, v int32) { fprops[i].Index = v }); err != nil {
			return nil, err
		}
		for i := 0; i < totalFavors; i++ {
			tidLen, err := r.readBoundedCount(1, 64)
			if err != nil {
				return nil, err
			}
			if tidLen > 0 {
				tids := make([]int32, tidLen)
				for j := 0; j < tidLen; j++ {
					u, err := r.readUvarint()
					if err != nil {
						return nil, err
					}
					tids[j] = unZigZag32(u)
				}
				fprops[i].TableID = tids
			}
			lkLen, err := r.readBoundedCount(1, 64)
			if err != nil {
				return nil, err
			}
			if lkLen > 0 {
				lks := make([]bool, lkLen)
				for j := 0; j < lkLen; j++ {
					b, err := r.readBoolByte()
					if err != nil {
						return nil, err
					}
					lks[j] = b
				}
				fprops[i].IsLock = lks
			}
		}
		offset := 0
		for i := 0; i < n; i++ {
			c := favorCounts[i]
			if c > 0 {
				out[i].FavorRemouldAttrs = fprops[offset : offset+c]
				offset += c
			}
		}
	}
	return out, nil
}

// ============================================================================
// Equips SoA v2 (Pre-sorted + Compact Bit-Packed + Sparse Extended Columns)
// ============================================================================

func encodeEquipsSoAV2(buf *bytes.Buffer, equips []*model.PlayerEquip) {
	valid := make([]*model.PlayerEquip, 0, len(equips))
	for _, e := range equips {
		if e != nil {
			valid = append(valid, e)
		}
	}
	sort.Slice(valid, func(i, j int) bool {
		a, b := valid[i], valid[j]
		if a.TableID != b.TableID {
			return a.TableID < b.TableID
		}
		if a.Quality != b.Quality {
			return a.Quality < b.Quality
		}
		if a.SuitID != b.SuitID {
			return a.SuitID < b.SuitID
		}
		return a.ID < b.ID
	})

	n := len(valid)
	writeUvarint(buf, uint64(n))
	if n == 0 {
		return
	}

	writeDeltaInt32Col(buf, n, func(i int) int32 { return valid[i].TableID })
	writeDeltaInt32Col(buf, n, func(i int) int32 { return valid[i].SuitID })
	writeDeltaInt32Col(buf, n, func(i int) int32 { return valid[i].ID })
	writeDeltaInt32Col(buf, n, func(i int) int32 { return valid[i].Time })

	metaLo := make([]byte, n)
	metaHi := make([]byte, n)
	extMask := make([]byte, n)
	var (
		escQuality      []int32
		escExtraQuality []int32
		escEnhanced     []int32
		escExtraCount   []int
		mains           []*model.EquipSubAttr
		extras          []model.EquipSubAttr
		expectedExtraNo []int32
	)
	for i, e := range valid {
		qCode := byte(7)
		if e.Quality >= 0 && e.Quality <= 6 {
			qCode = byte(e.Quality)
		} else {
			escQuality = append(escQuality, e.Quality)
		}
		eqCode := byte(7)
		if e.ExtraQuality >= 0 && e.ExtraQuality <= 6 {
			eqCode = byte(e.ExtraQuality)
		} else {
			escExtraQuality = append(escExtraQuality, e.ExtraQuality)
		}
		lo := (qCode << 1) | (eqCode << 4)
		if e.IsLock {
			lo |= 0x01
		}
		if e.MainAttrs != nil {
			lo |= 0x80
			mains = append(mains, e.MainAttrs)
		}
		metaLo[i] = lo

		enhCode := byte(31)
		if e.Enhanced >= 0 && e.Enhanced <= 30 {
			enhCode = byte(e.Enhanced)
		} else {
			escEnhanced = append(escEnhanced, e.Enhanced)
		}
		exCnt := len(e.ExtraAttrs)
		exCode := byte(7)
		if exCnt <= 6 {
			exCode = byte(exCnt)
		} else {
			escExtraCount = append(escExtraCount, exCnt)
		}
		metaHi[i] = enhCode | (exCode << 5)

		for subIdx, xa := range e.ExtraAttrs {
			extras = append(extras, xa)
			expectedExtraNo = append(expectedExtraNo, int32(subIdx+1))
		}

		var mask byte
		if e.AgID != 0 {
			mask |= 0x01
		}
		if e.Exp != 0 {
			mask |= 0x02
		}
		if e.Mark != 0 {
			mask |= 0x04
		}
		if e.Element != 0 {
			mask |= 0x08
		}
		if e.Career != 0 {
			mask |= 0x10
		}
		if e.AwakeAttr != 0 {
			mask |= 0x20
		}
		if e.AwakeLevel != 0 {
			mask |= 0x40
		}
		extMask[i] = mask
	}

	buf.Write(metaLo)
	buf.Write(metaHi)
	for _, v := range escQuality {
		writeUvarint(buf, zigZag32(v))
	}
	for _, v := range escExtraQuality {
		writeUvarint(buf, zigZag32(v))
	}
	for _, v := range escEnhanced {
		writeUvarint(buf, zigZag32(v))
	}
	for _, c := range escExtraCount {
		writeUvarint(buf, uint64(c))
	}

	buf.Write(extMask)
	for i, e := range valid {
		if extMask[i]&0x01 != 0 {
			writeUvarint(buf, zigZag32(e.AgID))
		}
	}
	for i, e := range valid {
		if extMask[i]&0x02 != 0 {
			writeUvarint(buf, zigZag32(e.Exp))
		}
	}
	for i, e := range valid {
		if extMask[i]&0x04 != 0 {
			writeUvarint(buf, zigZag32(e.Mark))
		}
	}
	for i, e := range valid {
		if extMask[i]&0x08 != 0 {
			writeUvarint(buf, zigZag32(e.Element))
		}
	}
	for i, e := range valid {
		if extMask[i]&0x10 != 0 {
			writeUvarint(buf, zigZag32(e.Career))
		}
	}
	for i, e := range valid {
		if extMask[i]&0x20 != 0 {
			writeUvarint(buf, zigZag32(e.AwakeAttr))
		}
	}
	for i, e := range valid {
		if extMask[i]&0x40 != 0 {
			writeUvarint(buf, zigZag32(e.AwakeLevel))
		}
	}

	if len(mains) > 0 {
		m := len(mains)
		mainMeta := make([]byte, m)
		mainNibbles := make([]byte, (m+1)/2)
		var (
			escMainPropEnum  []int32
			escMainIntensify []int32
			mainPropIDs      []int32
			mainNos          []int32
		)
		for i, ma := range mains {
			peCode := byte(31)
			if ma.PropEnum >= 0 && ma.PropEnum <= 30 {
				peCode = byte(ma.PropEnum)
			} else {
				escMainPropEnum = append(escMainPropEnum, ma.PropEnum)
			}
			mm := peCode
			if ma.Lock {
				mm |= 0x20
			}
			if ma.PropID != 0 {
				mm |= 0x40
				mainPropIDs = append(mainPropIDs, ma.PropID)
			}
			if ma.No != 0 {
				mm |= 0x80
				mainNos = append(mainNos, ma.No)
			}
			mainMeta[i] = mm

			intCode := byte(15)
			if ma.Intensify >= 0 && ma.Intensify <= 14 {
				intCode = byte(ma.Intensify)
			} else {
				escMainIntensify = append(escMainIntensify, ma.Intensify)
			}
			mainNibbles[i>>1] |= intCode << uint((i&1)*4)
		}
		buf.Write(mainMeta)
		buf.Write(mainNibbles)
		for _, v := range escMainPropEnum {
			writeUvarint(buf, zigZag32(v))
		}
		for _, v := range escMainIntensify {
			writeUvarint(buf, zigZag32(v))
		}
		writeDeltaInt32Col(buf, m, func(i int) int32 { return mains[i].Value })
		writeDeltaInt32Col(buf, len(mainPropIDs), func(i int) int32 { return mainPropIDs[i] })
		for _, v := range mainNos {
			writeUvarint(buf, zigZag32(v))
		}
	}

	if len(extras) > 0 {
		k := len(extras)
		extraMeta := make([]byte, k)
		lockBits := make([]byte, (k+7)/8)
		nonSeqNoBits := make([]byte, (k+7)/8)
		var (
			escExtraPropEnum  []int32
			escExtraIntensify []int32
			nonSeqNos         []int32
			zeroPropIDCount   int
			minPosPropID      int32
			hasPosPropID      bool
		)
		for i, x := range extras {
			peCode := byte(31)
			if x.PropEnum >= 0 && x.PropEnum <= 30 {
				peCode = byte(x.PropEnum)
			} else {
				escExtraPropEnum = append(escExtraPropEnum, x.PropEnum)
			}
			intCode := byte(7)
			if x.Intensify >= 0 && x.Intensify <= 6 {
				intCode = byte(x.Intensify)
			} else {
				escExtraIntensify = append(escExtraIntensify, x.Intensify)
			}
			extraMeta[i] = peCode | (intCode << 5)

			if x.Lock {
				lockBits[i>>3] |= 1 << uint(i&7)
			}
			if x.No != expectedExtraNo[i] {
				nonSeqNoBits[i>>3] |= 1 << uint(i&7)
				nonSeqNos = append(nonSeqNos, x.No)
			}
			if x.PropID == 0 {
				zeroPropIDCount++
			} else if x.PropID > 0 && (!hasPosPropID || x.PropID < minPosPropID) {
				minPosPropID = x.PropID
				hasPosPropID = true
			}
		}
		buf.Write(extraMeta)
		for _, v := range escExtraPropEnum {
			writeUvarint(buf, zigZag32(v))
		}
		for _, v := range escExtraIntensify {
			writeUvarint(buf, zigZag32(v))
		}
		buf.Write(lockBits)
		buf.Write(nonSeqNoBits)
		for _, v := range nonSeqNos {
			writeUvarint(buf, zigZag32(v))
		}

		switch {
		case zeroPropIDCount == k:
			buf.WriteByte(0)
		case zeroPropIDCount == 0:
			buf.WriteByte(1)
			writeUvarint(buf, zigZag32(minPosPropID))
			for _, x := range extras {
				writeUvarint(buf, zigZag32(x.PropID-minPosPropID))
			}
		default:
			buf.WriteByte(2)
			writeUvarint(buf, zigZag32(minPosPropID))
			nonZeroBits := make([]byte, (k+7)/8)
			for i, x := range extras {
				if x.PropID != 0 {
					nonZeroBits[i>>3] |= 1 << uint(i&7)
				}
			}
			buf.Write(nonZeroBits)
			for _, x := range extras {
				if x.PropID != 0 {
					writeUvarint(buf, zigZag32(x.PropID-minPosPropID))
				}
			}
		}

		writeZigZagInt32Col(buf, k, func(i int) int32 { return extras[i].Value })
	}
}

func decodeEquipsSoAV2(r *binReader) ([]*model.PlayerEquip, error) {
	n, err := r.readBoundedCount(3, transferMaxSoACount)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	out := make([]*model.PlayerEquip, n)
	for i := 0; i < n; i++ {
		out[i] = &model.PlayerEquip{}
	}

	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].TableID = v }); err != nil {
		return nil, err
	}
	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].SuitID = v }); err != nil {
		return nil, err
	}
	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].ID = v }); err != nil {
		return nil, err
	}
	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].Time = v }); err != nil {
		return nil, err
	}

	metaLo, err := r.readFixedBytes(n)
	if err != nil {
		return nil, err
	}
	metaHi, err := r.readFixedBytes(n)
	if err != nil {
		return nil, err
	}

	var mains []*model.EquipSubAttr
	for i := 0; i < n; i++ {
		out[i].IsLock = (metaLo[i] & 0x01) != 0
		qCode := (metaLo[i] >> 1) & 0x07
		if qCode == 7 {
			u, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			out[i].Quality = unZigZag32(u)
		} else {
			out[i].Quality = int32(qCode)
		}
		if (metaLo[i] & 0x80) != 0 {
			ma := &model.EquipSubAttr{}
			out[i].MainAttrs = ma
			mains = append(mains, ma)
		}
	}
	for i := 0; i < n; i++ {
		eqCode := (metaLo[i] >> 4) & 0x07
		if eqCode == 7 {
			u, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			out[i].ExtraQuality = unZigZag32(u)
		} else {
			out[i].ExtraQuality = int32(eqCode)
		}
	}
	for i := 0; i < n; i++ {
		enhCode := metaHi[i] & 0x1F
		if enhCode == 31 {
			u, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			out[i].Enhanced = unZigZag32(u)
		} else {
			out[i].Enhanced = int32(enhCode)
		}
	}
	extraCounts := make([]int, n)
	totalExtras := 0
	for i := 0; i < n; i++ {
		exCode := metaHi[i] >> 5
		cnt := int(exCode)
		if exCode == 7 {
			c, err := r.readBoundedCount(1, 64)
			if err != nil {
				return nil, err
			}
			cnt = c
		}
		extraCounts[i] = cnt
		totalExtras += cnt
		if totalExtras > transferMaxSoACount {
			return nil, fmt.Errorf("%w: extra attrs exceed limit", ErrSaveTransferInvalid)
		}
	}

	extMask, err := r.readFixedBytes(n)
	if err != nil {
		return nil, err
	}
	readSparseInt32 := func(bit byte, set func(int, int32)) error {
		for i := 0; i < n; i++ {
			if extMask[i]&bit != 0 {
				u, err := r.readUvarint()
				if err != nil {
					return err
				}
				set(i, unZigZag32(u))
			}
		}
		return nil
	}
	if err := readSparseInt32(0x01, func(i int, v int32) { out[i].AgID = v }); err != nil {
		return nil, err
	}
	if err := readSparseInt32(0x02, func(i int, v int32) { out[i].Exp = v }); err != nil {
		return nil, err
	}
	if err := readSparseInt32(0x04, func(i int, v int32) { out[i].Mark = v }); err != nil {
		return nil, err
	}
	if err := readSparseInt32(0x08, func(i int, v int32) { out[i].Element = v }); err != nil {
		return nil, err
	}
	if err := readSparseInt32(0x10, func(i int, v int32) { out[i].Career = v }); err != nil {
		return nil, err
	}
	if err := readSparseInt32(0x20, func(i int, v int32) { out[i].AwakeAttr = v }); err != nil {
		return nil, err
	}
	if err := readSparseInt32(0x40, func(i int, v int32) { out[i].AwakeLevel = v }); err != nil {
		return nil, err
	}

	if len(mains) > 0 {
		m := len(mains)
		mainMeta, err := r.readFixedBytes(m)
		if err != nil {
			return nil, err
		}
		mainNibbles, err := r.readFixedBytes((m + 1) / 2)
		if err != nil {
			return nil, err
		}
		for i := 0; i < m; i++ {
			mains[i].Lock = (mainMeta[i] & 0x20) != 0
			peCode := mainMeta[i] & 0x1F
			if peCode == 31 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				mains[i].PropEnum = unZigZag32(u)
			} else {
				mains[i].PropEnum = int32(peCode)
			}
		}
		for i := 0; i < m; i++ {
			intCode := (mainNibbles[i>>1] >> uint((i&1)*4)) & 0x0F
			if intCode == 15 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				mains[i].Intensify = unZigZag32(u)
			} else {
				mains[i].Intensify = int32(intCode)
			}
		}
		if err := readDeltaInt32Col(r, m, func(i int, v int32) { mains[i].Value = v }); err != nil {
			return nil, err
		}
		var propIDPrev int32
		for i := 0; i < m; i++ {
			if (mainMeta[i] & 0x40) != 0 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				propIDPrev += unZigZag32(u)
				mains[i].PropID = propIDPrev
			}
		}
		for i := 0; i < m; i++ {
			if (mainMeta[i] & 0x80) != 0 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				mains[i].No = unZigZag32(u)
			}
		}
	}

	if totalExtras > 0 {
		if totalExtras > r.remaining() {
			return nil, fmt.Errorf("%w: extra attrs count %d exceeds remaining bytes %d", ErrSaveTransferInvalid, totalExtras, r.remaining())
		}
		k := totalExtras
		extras := make([]model.EquipSubAttr, k)
		extraMeta, err := r.readFixedBytes(k)
		if err != nil {
			return nil, err
		}
		for i := 0; i < k; i++ {
			peCode := extraMeta[i] & 0x1F
			if peCode == 31 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				extras[i].PropEnum = unZigZag32(u)
			} else {
				extras[i].PropEnum = int32(peCode)
			}
		}
		for i := 0; i < k; i++ {
			intCode := extraMeta[i] >> 5
			if intCode == 7 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				extras[i].Intensify = unZigZag32(u)
			} else {
				extras[i].Intensify = int32(intCode)
			}
		}
		lockBits, err := r.readFixedBytes((k + 7) / 8)
		if err != nil {
			return nil, err
		}
		for i := 0; i < k; i++ {
			extras[i].Lock = (lockBits[i>>3] & (1 << uint(i&7))) != 0
		}
		nonSeqNoBits, err := r.readFixedBytes((k + 7) / 8)
		if err != nil {
			return nil, err
		}
		idx := 0
		for i := 0; i < n; i++ {
			c := extraCounts[i]
			for subIdx := 0; subIdx < c; subIdx++ {
				if (nonSeqNoBits[idx>>3] & (1 << uint(idx&7))) != 0 {
					u, err := r.readUvarint()
					if err != nil {
						return nil, err
					}
					extras[idx].No = unZigZag32(u)
				} else {
					extras[idx].No = int32(subIdx + 1)
				}
				idx++
			}
		}

		propIDMode, err := r.readByte()
		if err != nil {
			return nil, err
		}
		switch propIDMode {
		case 0:
			// all zero
		case 1:
			baseU, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			base := unZigZag32(baseU)
			for i := 0; i < k; i++ {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				extras[i].PropID = base + unZigZag32(u)
			}
		case 2:
			baseU, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			base := unZigZag32(baseU)
			nonZeroBits, err := r.readFixedBytes((k + 7) / 8)
			if err != nil {
				return nil, err
			}
			for i := 0; i < k; i++ {
				if (nonZeroBits[i>>3] & (1 << uint(i&7))) != 0 {
					u, err := r.readUvarint()
					if err != nil {
						return nil, err
					}
					extras[i].PropID = base + unZigZag32(u)
				}
			}
		default:
			return nil, fmt.Errorf("%w: invalid extra propID mode %d", ErrSaveTransferInvalid, propIDMode)
		}

		if err := readZigZagInt32Col(r, k, func(i int, v int32) { extras[i].Value = v }); err != nil {
			return nil, err
		}

		offset := 0
		for i := 0; i < n; i++ {
			c := extraCounts[i]
			if c > 0 {
				out[i].ExtraAttrs = make([]model.EquipSubAttr, c)
				copy(out[i].ExtraAttrs, extras[offset:offset+c])
				offset += c
			}
		}
	}
	return out, nil
}

// ============================================================================
// ArmorGirls SoA v2 (Pre-sorted + Compact Bit-Packed + Sparse Optional Fields)
// ============================================================================

func isAllZeroSixSlots(eq []int32) bool {
	if len(eq) != 6 {
		return false
	}
	for _, v := range eq {
		if v != 0 {
			return false
		}
	}
	return true
}

func encodeArmorGirlsSoAV2(buf *bytes.Buffer, girls []*model.ArmorGirl) {
	valid := make([]*model.ArmorGirl, 0, len(girls))
	for _, g := range girls {
		if g != nil {
			valid = append(valid, g)
		}
	}
	sort.Slice(valid, func(i, j int) bool {
		a, b := valid[i], valid[j]
		if a.TableID != b.TableID {
			return a.TableID < b.TableID
		}
		return a.GUID < b.GUID
	})

	n := len(valid)
	writeUvarint(buf, uint64(n))
	if n == 0 {
		return
	}

	writeDeltaInt32Col(buf, n, func(i int) int32 { return valid[i].TableID })
	writeDeltaInt32Col(buf, n, func(i int) int32 { return valid[i].GUID })
	writeZigZagInt32Col(buf, n, func(i int) int32 { return valid[i].FashionID - valid[i].TableID*10 })

	levelBytes := make([]byte, n)
	agMeta0 := make([]byte, n)
	agMeta1 := make([]byte, n)
	var (
		escLevel      []int32
		escStar       []int32
		escAwake      []int32
		escRank       []int32
		escSkillCount []int
		optGirls      []*model.ArmorGirl
		optMask       []byte
		skills        []*model.ArmorGirlSkill
		customEquips  [][]int32
	)

	for i, g := range valid {
		if g.Level >= 0 && g.Level <= 254 {
			levelBytes[i] = byte(g.Level)
		} else {
			levelBytes[i] = 255
			escLevel = append(escLevel, g.Level)
		}

		starCode := byte(7)
		if g.Star >= 0 && g.Star <= 6 {
			starCode = byte(g.Star)
		} else {
			escStar = append(escStar, g.Star)
		}
		awakeCode := byte(7)
		if g.AwakeLevel >= 0 && g.AwakeLevel <= 6 {
			awakeCode = byte(g.AwakeLevel)
		} else {
			escAwake = append(escAwake, g.AwakeLevel)
		}

		favorCnt := 0
		for _, fp := range g.FavorRemouldAttrs {
			if fp != nil {
				favorCnt++
			}
		}
		var om byte
		if g.CurExp != 0 {
			om |= 0x01
		}
		if g.Favorability != 0 {
			om |= 0x02
		}
		if g.FavorTime != 0 {
			om |= 0x04
		}
		if g.FavorType != 0 {
			om |= 0x08
		}
		if g.SuperCatBallId != 0 {
			om |= 0x10
		}
		if favorCnt > 0 {
			om |= 0x20
		}

		m0 := starCode | (awakeCode << 3)
		if g.IsLock {
			m0 |= 0x40
		}
		if om != 0 {
			m0 |= 0x80
			optGirls = append(optGirls, g)
			optMask = append(optMask, om)
		}
		agMeta0[i] = m0

		rankCode := byte(15)
		if g.Rank >= 0 && g.Rank <= 14 {
			rankCode = byte(g.Rank)
		} else {
			escRank = append(escRank, g.Rank)
		}
		var eqMode byte
		switch {
		case g.Equips == nil:
			eqMode = 0
		case isAllZeroSixSlots(g.Equips):
			eqMode = 1
		default:
			eqMode = 2
			customEquips = append(customEquips, g.Equips)
		}
		skCnt := 0
		for _, sk := range g.Skills {
			if sk != nil {
				skCnt++
				skills = append(skills, sk)
			}
		}
		var skTag byte
		switch skCnt {
		case 0:
			skTag = 0
		case 3:
			skTag = 1
		case 2:
			skTag = 2
		default:
			skTag = 3
			escSkillCount = append(escSkillCount, skCnt)
		}
		agMeta1[i] = rankCode | (eqMode << 4) | (skTag << 6)
	}

	buf.Write(levelBytes)
	for _, v := range escLevel {
		writeUvarint(buf, zigZag32(v))
	}
	buf.Write(agMeta0)
	buf.Write(agMeta1)
	for _, v := range escStar {
		writeUvarint(buf, zigZag32(v))
	}
	for _, v := range escAwake {
		writeUvarint(buf, zigZag32(v))
	}
	for _, v := range escRank {
		writeUvarint(buf, zigZag32(v))
	}
	for _, c := range escSkillCount {
		writeUvarint(buf, uint64(c))
	}

	if len(optGirls) > 0 {
		buf.Write(optMask)
		for i, g := range optGirls {
			if optMask[i]&0x01 != 0 {
				writeUvarint(buf, zigZag32(g.CurExp))
			}
		}
		for i, g := range optGirls {
			if optMask[i]&0x02 != 0 {
				writeUvarint(buf, zigZag32(g.Favorability))
			}
		}
		for i, g := range optGirls {
			if optMask[i]&0x04 != 0 {
				writeUvarint(buf, zigZag64(g.FavorTime))
			}
		}
		for i, g := range optGirls {
			if optMask[i]&0x08 != 0 {
				writeUvarint(buf, zigZag32(g.FavorType))
			}
		}
		for i, g := range optGirls {
			if optMask[i]&0x10 != 0 {
				writeUvarint(buf, zigZag32(g.SuperCatBallId))
			}
		}
		var fprops []*model.FavorProp
		for i, g := range optGirls {
			if optMask[i]&0x20 == 0 {
				continue
			}
			cnt := 0
			for _, fp := range g.FavorRemouldAttrs {
				if fp != nil {
					cnt++
				}
			}
			writeUvarint(buf, uint64(cnt))
			for _, fp := range g.FavorRemouldAttrs {
				if fp != nil {
					fprops = append(fprops, fp)
				}
			}
		}
		if len(fprops) > 0 {
			writeZigZagInt32Col(buf, len(fprops), func(i int) int32 { return fprops[i].Index })
			for _, fp := range fprops {
				writeUvarint(buf, uint64(len(fp.TableID)))
				for _, tid := range fp.TableID {
					writeUvarint(buf, zigZag32(tid))
				}
				writeUvarint(buf, uint64(len(fp.IsLock)))
				for _, lk := range fp.IsLock {
					writeBoolByte(buf, lk)
				}
			}
		}
	}

	if len(skills) > 0 {
		writeDeltaInt32Col(buf, len(skills), func(i int) int32 { return skills[i].ID })
		skLvBytes := make([]byte, len(skills))
		var escSkLv []int32
		for i, sk := range skills {
			if sk.Level >= 0 && sk.Level <= 254 {
				skLvBytes[i] = byte(sk.Level)
			} else {
				skLvBytes[i] = 255
				escSkLv = append(escSkLv, sk.Level)
			}
		}
		buf.Write(skLvBytes)
		for _, v := range escSkLv {
			writeUvarint(buf, zigZag32(v))
		}
	}

	for _, eq := range customEquips {
		writeUvarint(buf, uint64(len(eq)))
		for _, eid := range eq {
			writeUvarint(buf, zigZag32(eid))
		}
	}
}

func decodeArmorGirlsSoAV2(r *binReader) ([]*model.ArmorGirl, error) {
	n, err := r.readBoundedCount(3, transferMaxSoACount)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	out := make([]*model.ArmorGirl, n)
	for i := 0; i < n; i++ {
		out[i] = &model.ArmorGirl{}
	}

	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].TableID = v }); err != nil {
		return nil, err
	}
	if err := readDeltaInt32Col(r, n, func(i int, v int32) { out[i].GUID = v }); err != nil {
		return nil, err
	}
	if err := readZigZagInt32Col(r, n, func(i int, v int32) { out[i].FashionID = out[i].TableID*10 + v }); err != nil {
		return nil, err
	}

	levelBytes, err := r.readFixedBytes(n)
	if err != nil {
		return nil, err
	}
	for i := 0; i < n; i++ {
		if levelBytes[i] == 255 {
			u, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			out[i].Level = unZigZag32(u)
		} else {
			out[i].Level = int32(levelBytes[i])
		}
	}

	agMeta0, err := r.readFixedBytes(n)
	if err != nil {
		return nil, err
	}
	agMeta1, err := r.readFixedBytes(n)
	if err != nil {
		return nil, err
	}

	var optIdx []int
	for i := 0; i < n; i++ {
		starCode := agMeta0[i] & 0x07
		if starCode == 7 {
			u, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			out[i].Star = unZigZag32(u)
		} else {
			out[i].Star = int32(starCode)
		}
		out[i].IsLock = (agMeta0[i] & 0x40) != 0
		if (agMeta0[i] & 0x80) != 0 {
			optIdx = append(optIdx, i)
		}
	}
	for i := 0; i < n; i++ {
		awakeCode := (agMeta0[i] >> 3) & 0x07
		if awakeCode == 7 {
			u, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			out[i].AwakeLevel = unZigZag32(u)
		} else {
			out[i].AwakeLevel = int32(awakeCode)
		}
	}
	for i := 0; i < n; i++ {
		rankCode := agMeta1[i] & 0x0F
		if rankCode == 15 {
			u, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			out[i].Rank = unZigZag32(u)
		} else {
			out[i].Rank = int32(rankCode)
		}
	}

	skillCounts := make([]int, n)
	totalSkills := 0
	for i := 0; i < n; i++ {
		skTag := agMeta1[i] >> 6
		var cnt int
		switch skTag {
		case 0:
			cnt = 0
		case 1:
			cnt = 3
		case 2:
			cnt = 2
		case 3:
			c, err := r.readBoundedCount(1, 32)
			if err != nil {
				return nil, err
			}
			cnt = c
		}
		skillCounts[i] = cnt
		totalSkills += cnt
		if totalSkills > transferMaxSoACount {
			return nil, fmt.Errorf("%w: skills exceed limit", ErrSaveTransferInvalid)
		}
	}

	if len(optIdx) > 0 {
		optMask, err := r.readFixedBytes(len(optIdx))
		if err != nil {
			return nil, err
		}
		for k, gi := range optIdx {
			if optMask[k]&0x01 != 0 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				out[gi].CurExp = unZigZag32(u)
			}
		}
		for k, gi := range optIdx {
			if optMask[k]&0x02 != 0 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				out[gi].Favorability = unZigZag32(u)
			}
		}
		for k, gi := range optIdx {
			if optMask[k]&0x04 != 0 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				out[gi].FavorTime = unZigZag64(u)
			}
		}
		for k, gi := range optIdx {
			if optMask[k]&0x08 != 0 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				out[gi].FavorType = unZigZag32(u)
			}
		}
		for k, gi := range optIdx {
			if optMask[k]&0x10 != 0 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				out[gi].SuperCatBallId = unZigZag32(u)
			}
		}

		type favorHolder struct {
			girlIdx int
			count   int
		}
		var holders []favorHolder
		totalFavors := 0
		for k, gi := range optIdx {
			if optMask[k]&0x20 == 0 {
				continue
			}
			cnt, err := r.readBoundedCount(1, 32)
			if err != nil {
				return nil, err
			}
			holders = append(holders, favorHolder{girlIdx: gi, count: cnt})
			totalFavors += cnt
			if totalFavors > transferMaxSoACount {
				return nil, fmt.Errorf("%w: favor props exceed limit", ErrSaveTransferInvalid)
			}
		}
		if totalFavors > 0 {
			fprops := make([]*model.FavorProp, totalFavors)
			for i := range fprops {
				fprops[i] = &model.FavorProp{}
			}
			if err := readZigZagInt32Col(r, totalFavors, func(i int, v int32) { fprops[i].Index = v }); err != nil {
				return nil, err
			}
			for i := 0; i < totalFavors; i++ {
				tidLen, err := r.readBoundedCount(1, 64)
				if err != nil {
					return nil, err
				}
				if tidLen > 0 {
					tids := make([]int32, tidLen)
					for j := 0; j < tidLen; j++ {
						u, err := r.readUvarint()
						if err != nil {
							return nil, err
						}
						tids[j] = unZigZag32(u)
					}
					fprops[i].TableID = tids
				}
				lkLen, err := r.readBoundedCount(1, 64)
				if err != nil {
					return nil, err
				}
				if lkLen > 0 {
					lks := make([]bool, lkLen)
					for j := 0; j < lkLen; j++ {
						b, err := r.readBoolByte()
						if err != nil {
							return nil, err
						}
						lks[j] = b
					}
					fprops[i].IsLock = lks
				}
			}
			offset := 0
			for _, h := range holders {
				if h.count > 0 {
					out[h.girlIdx].FavorRemouldAttrs = fprops[offset : offset+h.count]
					offset += h.count
				}
			}
		}
	}

	if totalSkills > 0 {
		if totalSkills > r.remaining() {
			return nil, fmt.Errorf("%w: skills count %d exceeds remaining bytes %d", ErrSaveTransferInvalid, totalSkills, r.remaining())
		}
		skills := make([]*model.ArmorGirlSkill, totalSkills)
		for i := range skills {
			skills[i] = &model.ArmorGirlSkill{}
		}
		if err := readDeltaInt32Col(r, totalSkills, func(i int, v int32) { skills[i].ID = v }); err != nil {
			return nil, err
		}
		skLvBytes, err := r.readFixedBytes(totalSkills)
		if err != nil {
			return nil, err
		}
		for i := 0; i < totalSkills; i++ {
			if skLvBytes[i] == 255 {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				skills[i].Level = unZigZag32(u)
			} else {
				skills[i].Level = int32(skLvBytes[i])
			}
		}
		offset := 0
		for i := 0; i < n; i++ {
			c := skillCounts[i]
			if c > 0 {
				out[i].Skills = skills[offset : offset+c]
				offset += c
			}
		}
	}

	for i := 0; i < n; i++ {
		eqMode := (agMeta1[i] >> 4) & 0x03
		switch eqMode {
		case 0:
			// nil
		case 1:
			out[i].Equips = make([]int32, 6)
		case 2:
			slotLen, err := r.readBoundedCount(1, 32)
			if err != nil {
				return nil, err
			}
			slots := make([]int32, slotLen)
			for j := 0; j < slotLen; j++ {
				u, err := r.readUvarint()
				if err != nil {
					return nil, err
				}
				slots[j] = unZigZag32(u)
			}
			out[i].Equips = slots
		default:
			return nil, fmt.Errorf("%w: invalid armor girl equip mode %d", ErrSaveTransferInvalid, eqMode)
		}
	}
	return out, nil
}

// ============================================================================
// Lightweight Domains: Reflection-driven Zero-stripping Compact JSON
// ============================================================================

// encodeOtherDomainsJSON serializes all lightweight per-UID domains from shard
// while stripping zero/empty struct fields (preserving all map keys and slice elements).
func encodeOtherDomainsJSON(shard *storeSnapshot, uid int32, hasEquips, hasGirls bool) ([]byte, int, error) {
	if shard == nil {
		return nil, 0, nil
	}
	v := reflect.ValueOf(shard).Elem()
	t := v.Type()
	doc := make(map[string]any, t.NumField())
	modCount := 0
	if hasEquips {
		modCount++
	}
	if hasGirls {
		modCount++
	}
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		jsonName := jsonFieldName(sf)
		if jsonName == "" || isNonTransferSnapshotField(jsonName) {
			continue
		}
		fv := v.Field(i)
		if fv.Kind() != reflect.Map || fv.Len() == 0 {
			continue
		}
		// Only export the target player's entry for uid-keyed maps.
		entry := fv.MapIndex(reflect.ValueOf(uid))
		if !entry.IsValid() {
			continue
		}
		compacted := compactValue(entry)
		if compacted == nil {
			// Preserve explicit empty slice/map bucket if top-level domain exists.
			compacted = emptyContainerFor(entry.Type())
			if compacted == nil {
				continue
			}
		}
		modCount++
		doc[jsonName] = map[string]any{
			strconv.FormatInt(int64(uid), 10): compacted,
		}
	}
	if len(doc) == 0 {
		return nil, modCount, nil
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, 0, err
	}
	return raw, modCount, nil
}

func isNonTransferSnapshotField(jsonName string) bool {
	switch jsonName {
	case "accounts", "player_by_account", "player_by_name", "token_to_uid", "account_tokens",
		"player_equips", "player_armor_girls", "chat_history", "guilds", "player_guild",
		"guild_join_cds", "section_recommend_teams",
		"next_uid", "next_aguid", "next_temp_uid", "next_super_cat_ball_id",
		"last_super_cat_ball_update_time", "rank_seed_reset_v1", "last_equip_update_time",
		"last_item_update_time", "next_guild_id":
		return true
	}
	return false
}

func countNonEmptyDomains(shard *storeSnapshot, hasEquips, hasGirls bool) int {
	count := 0
	if hasEquips {
		count++
	}
	if hasGirls {
		count++
	}
	if shard == nil {
		return count
	}
	v := reflect.ValueOf(shard).Elem()
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		jsonName := jsonFieldName(sf)
		if jsonName == "" || isNonTransferSnapshotField(jsonName) {
			continue
		}
		fv := v.Field(i)
		if fv.Kind() == reflect.Map && fv.Len() > 0 {
			count++
		}
	}
	return count
}

func jsonFieldName(sf reflect.StructField) string {
	if sf.PkgPath != "" {
		return ""
	}
	tag := sf.Tag.Get("json")
	if tag == "-" {
		return ""
	}
	if comma := strings.IndexByte(tag, ','); comma >= 0 {
		tag = tag[:comma]
	}
	if tag == "" {
		return sf.Name
	}
	return tag
}

func emptyContainerFor(t reflect.Type) any {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Slice:
		return []any{}
	case reflect.Map, reflect.Struct:
		return map[string]any{}
	default:
		return nil
	}
}

// compactValue converts a typed Go value to a zero/empty-omitted JSON tree for structs
// while strictly preserving every map key and slice element.
func compactValue(rv reflect.Value) any {
	if !rv.IsValid() {
		return nil
	}
	for rv.Kind() == reflect.Ptr || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Struct:
		// Respect types like time.Time that implement json.Marshaler cleanly.
		if _, ok := rv.Interface().(json.Marshaler); ok {
			return rv.Interface()
		}
		t := rv.Type()
		m := make(map[string]any)
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			name := jsonFieldName(sf)
			if name == "" {
				continue
			}
			fv := rv.Field(i)
			if isZeroOrEmptyReflect(fv) {
				continue
			}
			cv := compactValue(fv)
			if cv == nil {
				continue
			}
			m[name] = cv
		}
		return m
	case reflect.Map:
		m := make(map[string]any, rv.Len())
		keys := rv.MapKeys()
		sort.Slice(keys, func(i, j int) bool {
			return keyString(keys[i]) < keyString(keys[j])
		})
		for _, k := range keys {
			ks := keyString(k)
			mv := rv.MapIndex(k)
			cv := compactValue(mv)
			if cv == nil {
				// Map keys must NEVER be dropped: preserve explicit zero/empty value.
				m[ks] = zeroFallbackForType(mv.Type())
			} else {
				m[ks] = cv
			}
		}
		return m
	case reflect.Slice, reflect.Array:
		// []byte marshals as base64 string directly via encoding/json.
		if rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.Uint8 {
			return rv.Interface()
		}
		arr := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			ev := rv.Index(i)
			cv := compactValue(ev)
			if cv == nil {
				arr[i] = zeroFallbackForType(ev.Type())
			} else {
				arr[i] = cv
			}
		}
		return arr
	default:
		return rv.Interface()
	}
}

func zeroFallbackForType(t reflect.Type) any {
	if t.Kind() == reflect.Ptr {
		return nil
	}
	return reflect.Zero(t).Interface()
}

func isZeroOrEmptyReflect(rv reflect.Value) bool {
	if !rv.IsValid() {
		return true
	}
	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface:
		return rv.IsNil()
	case reflect.Slice, reflect.Map:
		return rv.IsNil() || rv.Len() == 0
	case reflect.String:
		return rv.Len() == 0
	case reflect.Bool:
		return !rv.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return rv.Float() == 0
	case reflect.Struct:
		return rv.IsZero()
	}
	return false
}

// ============================================================================
// Binary Encoding Primitives (Varint / ZigZag / Delta / Bounded Reader)
// ============================================================================

func zigZag32(n int32) uint64 {
	return uint64(uint32((n << 1) ^ (n >> 31)))
}

func unZigZag32(u uint64) int32 {
	v := uint32(u)
	return int32((v >> 1) ^ -(v & 1))
}

func zigZag64(n int64) uint64 {
	return uint64((n << 1) ^ (n >> 63))
}

func unZigZag64(u uint64) int64 {
	return int64((u >> 1) ^ -(u & 1))
}

func writeUvarint(buf *bytes.Buffer, v uint64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], v)
	buf.Write(tmp[:n])
}

func writeBoolByte(buf *bytes.Buffer, b bool) {
	if b {
		buf.WriteByte(1)
	} else {
		buf.WriteByte(0)
	}
}

func writeString(buf *bytes.Buffer, s string) {
	writeUvarint(buf, uint64(len(s)))
	buf.WriteString(s)
}

func writeBytes(buf *bytes.Buffer, b []byte) {
	writeUvarint(buf, uint64(len(b)))
	buf.Write(b)
}

func writeDeltaInt32Col(buf *bytes.Buffer, n int, get func(int) int32) {
	var prev int32
	for i := 0; i < n; i++ {
		cur := get(i)
		writeUvarint(buf, zigZag32(cur-prev))
		prev = cur
	}
}

func writeZigZagInt32Col(buf *bytes.Buffer, n int, get func(int) int32) {
	for i := 0; i < n; i++ {
		writeUvarint(buf, zigZag32(get(i)))
	}
}

type binReader struct {
	data []byte
	pos  int
}

func (r *binReader) remaining() int {
	return len(r.data) - r.pos
}

func (r *binReader) readByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, fmt.Errorf("%w: unexpected EOF", ErrSaveTransferInvalid)
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *binReader) readBoolByte() (bool, error) {
	b, err := r.readByte()
	if err != nil {
		return false, err
	}
	if b > 1 {
		return false, fmt.Errorf("%w: invalid bool byte %d", ErrSaveTransferInvalid, b)
	}
	return b == 1, nil
}

func (r *binReader) readUvarint() (uint64, error) {
	v, n := binary.Uvarint(r.data[r.pos:])
	if n <= 0 {
		return 0, fmt.Errorf("%w: invalid uvarint", ErrSaveTransferInvalid)
	}
	r.pos += n
	return v, nil
}

func (r *binReader) readBoundedCount(minBytesPerItem, maxCount int) (int, error) {
	u, err := r.readUvarint()
	if err != nil {
		return 0, err
	}
	if u > uint64(maxCount) {
		return 0, fmt.Errorf("%w: count %d exceeds limit %d", ErrSaveTransferInvalid, u, maxCount)
	}
	c := int(u)
	if minBytesPerItem > 0 && c*minBytesPerItem > r.remaining() {
		return 0, fmt.Errorf("%w: count %d exceeds remaining bytes %d", ErrSaveTransferInvalid, c, r.remaining())
	}
	return c, nil
}

func (r *binReader) readBytes() ([]byte, error) {
	n, err := r.readBoundedCount(1, transferMaxRawBytes)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	out := make([]byte, n)
	copy(out, r.data[r.pos:r.pos+n])
	r.pos += n
	return out, nil
}

func (r *binReader) readFixedBytes(n int) ([]byte, error) {
	if n < 0 || n > r.remaining() {
		return nil, fmt.Errorf("%w: unexpected EOF reading %d bytes (remaining %d)", ErrSaveTransferInvalid, n, r.remaining())
	}
	out := r.data[r.pos : r.pos+n]
	r.pos += n
	return out, nil
}

func (r *binReader) readString() (string, error) {
	b, err := r.readBytes()
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func readDeltaInt32Col(r *binReader, n int, set func(int, int32)) error {
	var prev int32
	for i := 0; i < n; i++ {
		u, err := r.readUvarint()
		if err != nil {
			return err
		}
		cur := prev + unZigZag32(u)
		set(i, cur)
		prev = cur
	}
	return nil
}

func readZigZagInt32Col(r *binReader, n int, set func(int, int32)) error {
	for i := 0; i < n; i++ {
		u, err := r.readUvarint()
		if err != nil {
			return err
		}
		set(i, unZigZag32(u))
	}
	return nil
}
