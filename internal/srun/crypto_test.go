package srun

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// 黄金向量由 scripts/gen_vectors.js 对提取的 portal-core v1.9.15 真实实现运行生成。
// 这些测试是 Go 端加密行为与原版完全一致的判定基准。

type vectorsFile struct {
	Alphabet  string `json:"alphabet"`
	BtoaCases []struct {
		Input  string `json:"input"`
		Output string `json:"output"`
	} `json:"btoa_cases"`
	LoginCases []struct {
		Name     string `json:"name"`
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
		IP       string `json:"ip"`
		Acid     string `json:"acid"`
		InfoJSON string `json:"info_json"`
		XxteaHex string `json:"xxtea_hex"`
		B64      string `json:"b64"`
		Info     string `json:"info"`
		HmacMD5  string `json:"hmac_md5"`
		Chksum   string `json:"chksum"`
	} `json:"login_cases"`
}

func loadVectors(t *testing.T) *vectorsFile {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "vectors.json"))
	if err != nil {
		t.Fatalf("读取黄金向量失败(可用 scripts/gen_vectors.js 重新生成): %v", err)
	}
	var v vectorsFile
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("解析黄金向量失败: %v", err)
	}
	if len(v.LoginCases) == 0 {
		t.Fatal("黄金向量为空")
	}
	return &v
}

func TestGoldenEncodeUserInfo(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.LoginCases {
		info, err := EncodeUserInfo(c.Username, c.Password, c.IP, c.Acid, c.Token)
		if err != nil {
			t.Fatalf("[%s] EncodeUserInfo 出错: %v", c.Name, err)
		}
		if info != c.Info {
			t.Errorf("[%s] info 不一致:\n got %s\nwant %s", c.Name, info, c.Info)
		}
		if strings.TrimPrefix(info, "{SRBX1}") != c.B64 {
			t.Errorf("[%s] b64 部分不一致", c.Name)
		}
		// XXTEA 原始字节级对照
		words := xxteaEncrypt(strToWords(c.InfoJSON, true), strToWords(c.Token, false))
		var buf bytes.Buffer
		for _, w := range words {
			var b [4]byte
			binary.LittleEndian.PutUint32(b[:], w)
			buf.Write(b[:])
		}
		if got := hex.EncodeToString(buf.Bytes()); got != c.XxteaHex {
			t.Errorf("[%s] xxtea 字节不一致:\n got %s\nwant %s", c.Name, got, c.XxteaHex)
		}
	}
}

func TestGoldenJSONFieldOrder(t *testing.T) {
	// info JSON 的键序与取值必须与 JS JSON.stringify 完全一致
	v := loadVectors(t)
	c := v.LoginCases[0]
	want := `{"username":"` + c.Username + `","password":"` + c.Password + `","ip":"` + c.IP + `","acid":"` + c.Acid + `","enc_ver":"srun_bx1"}`
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(loginInfo{c.Username, c.Password, c.IP, c.Acid, "srun_bx1"}); err != nil {
		t.Fatal(err)
	}
	if got := string(bytes.TrimRight(buf.Bytes(), "\n")); got != want || want != c.InfoJSON {
		t.Errorf("JSON 键序/内容不一致:\n got %s\nwant %s", got, want)
	}
}

func TestGoldenHMACAndChksum(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.LoginCases {
		if got := HMACMD5Hex(c.Password, c.Token); got != c.HmacMD5 {
			t.Errorf("[%s] hmac 不一致: got %s want %s", c.Name, got, c.HmacMD5)
		}
		got := Chksum(c.Token, c.Username, c.HmacMD5, c.Acid, c.IP, c.Info, 200, 0)
		if got != c.Chksum {
			t.Errorf("[%s] chksum 不一致: got %s want %s", c.Name, got, c.Chksum)
		}
	}
}

func TestGoldenCustomBase64(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.BtoaCases {
		if got := srunBase64.EncodeToString([]byte(c.Input)); got != c.Output {
			t.Errorf("btoa(%q) 不一致: got %s want %s", c.Input, got, c.Output)
		}
		// 解码回环
		back, err := srunBase64.DecodeString(c.Output)
		if err != nil || string(back) != c.Input {
			t.Errorf("btoa 解码失败: %v / %q", err, back)
		}
	}
	if v.Alphabet != srunAlphabet {
		t.Errorf("码表与黄金向量不一致: %s", v.Alphabet)
	}
}

// ---------------------------------------------------------------------------
// XXTEA 解密(测试专用):结构级验证 —— 用 Go 实现的逆运算解开黄金向量,
// 必须还原出原始 info JSON,证明对加密内部结构的理解与原实现一致。
// ---------------------------------------------------------------------------

func xxteaDecryptWords(v, k []uint32) []uint32 {
	kk := make([]uint32, 4)
	copy(kk, k)
	n := len(v) - 1 // 测试向量保证 n >= 1
	const delta = uint32(0x9E3779B9)
	q := 6 + 52/(n+1)
	sum := delta * uint32(q)
	for ; q > 0; q-- {
		e := (sum >> 2) & 3
		// 撤销收尾段(p==n):加密时 z=v[n-1]、y=v[0](均为本轮加密后的值)
		y := v[0]
		z := v[n-1]
		m := (z>>5 ^ y<<2) + ((y>>3 ^ z<<4) ^ (sum ^ y)) + (kk[(n&3)^int(e)] ^ z)
		v[n] -= m
		// 撤销 p=n-1..0:z=v[p-1](p==0 时为本轮加密前的 v[n])、y=v[p+1](本轮加密前)
		for p := n - 1; p >= 0; p-- {
			y = v[p+1]
			if p == 0 {
				z = v[n]
			} else {
				z = v[p-1]
			}
			m = (z>>5 ^ y<<2) + ((y>>3 ^ z<<4) ^ (sum ^ y)) + (kk[(p&3)^int(e)] ^ z)
			v[p] -= m
		}
		sum -= delta
	}
	return v
}

func bytesToWords(b []byte) []uint32 {
	words := make([]uint32, len(b)/4)
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(b[4*i:])
	}
	return words
}

// wordsToString 把词组还原为字符串(仅测试用):
// 与原版 l(a,false) 一致,每个字节是一个独立的 UTF-16 码元;末词为有效码元数。
func wordsToString(v []uint32) string {
	units := make([]uint16, 0, 4*len(v))
	for _, w := range v {
		units = append(units, uint16(w&0xFF), uint16(w>>8)&0xFF, uint16(w>>16)&0xFF, uint16(w>>24)&0xFF)
	}
	if n := int(v[len(v)-1]); n >= 0 && n <= len(units) {
		return string(utf16.Decode(units[:n]))
	}
	return string(utf16.Decode(units))
}

func TestXxteaDecryptRoundTrip(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.LoginCases {
		raw, err := srunBase64.DecodeString(strings.TrimPrefix(c.Info, "{SRBX1}"))
		if err != nil {
			t.Fatalf("[%s] base64 解码失败: %v", c.Name, err)
		}
		words := xxteaDecryptWords(bytesToWords(raw), strToWords(c.Token, false))
		got := wordsToString(words)
		// 回环断言仅对纯 ASCII 输入成立:srun 打包把 UTF-16 码元按字节重叠进 32 位字,
		// 非 ASCII 码元在打包时即有损(原 JS 实现同样如此),正向行为以黄金向量为准。
		if isASCII(c.InfoJSON) && got != c.InfoJSON {
			t.Errorf("[%s] 解密回环不一致:\n got %q\nwant %q", c.Name, got, c.InfoJSON)
		}
	}
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 0x7F {
			return false
		}
	}
	return true
}
