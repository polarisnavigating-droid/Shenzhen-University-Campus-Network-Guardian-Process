// Package srun —— Srun 认证协议实现(深大校园网使用的认证协议)。
// 由 pkg 单文件 portal 内嵌的 portal-core v1.9.15(dist/runtime.js)协议级移植,
// 加密行为以 scripts/gen_vectors.js 产出的黄金向量为基准(internal/srun/testdata/vectors.json)。
package srun

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"strconv"
	"unicode/utf16"
)

// srunAlphabet 是 customBase64.js 的自定义 base64 码表(替代标准 A-Za-z0-9+/),
// 填充字符与标准一致,为 '='。
const srunAlphabet = "LVoJPiCN2R8G90yg+hmFHuacZ1OWMnrsSTXkYpUq/3dlbfKwv6xztjI7DeBE45QA"

var srunBase64 = base64.NewEncoding(srunAlphabet)

// loginInfo 对应 JS 端 JSON.stringify({username,password,ip,acid,enc_ver}) 的对象。
// 字段顺序不可变动 —— JS 对象字面量顺序即 JSON 键序,服务器端按此解析。
type loginInfo struct {
	Username string `json:"username"`
	Password string `json:"password"`
	IP       string `json:"ip"`
	Acid     string `json:"acid"`
	EncVer   string `json:"enc_ver"`
}

// EncodeUserInfo 生成登录参数 info:
//
//	{SRBX1} + 自定义码表base64( XXTEA_srun(JSON(info), token) )
//
// 与 runtime.js 的 encodeUserInfo 等价。JSON 序列化关闭 HTML 转义
// (JS 的 JSON.stringify 不转义 <>&,Go 默认会,不一致会导致校验失败)。
func EncodeUserInfo(username, password, ip, acid, token string) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(loginInfo{
		Username: username,
		Password: password,
		IP:       ip,
		Acid:     acid,
		EncVer:   "srun_bx1",
	}); err != nil {
		return "", err
	}
	infoJSON := bytes.TrimRight(buf.Bytes(), "\n")

	words := xxteaEncrypt(strToWords(string(infoJSON), true), strToWords(token, false))
	b := make([]byte, 4*len(words))
	for i, w := range words {
		binary.LittleEndian.PutUint32(b[4*i:], w)
	}
	return "{SRBX1}" + srunBase64.EncodeToString(b), nil
}

// HMACMD5Hex 与 cli/index.js 的 hmac() 一致:HMAC-MD5(message, key=token) 的十六进制。
func HMACMD5Hex(message, key string) string {
	mac := hmac.New(md5.New, []byte(key))
	mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

// SHA1Hex 与 cli/index.js 的 sha1() 一致。
func SHA1Hex(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// Chksum 与 coreAuth 的校验和一致:
//
//	SHA1( (token+用户名)(token+密码HMAC)(token+acid)(token+ip)(token+n)(token+类型)(token+info) )
//
// 每一段都以 token 为前缀。n 恒为 200,clientType 在 CLI 场景恒为 0。
func Chksum(token, username, hmacPassword, acid, ip, info string, n, clientType int) string {
	h := sha1.New()
	parts := []string{username, hmacPassword, acid, ip, strconv.Itoa(n), strconv.Itoa(clientType), info}
	for _, p := range parts {
		io.WriteString(h, token) //nolint:errcheck // hash.Write 不会失败
		io.WriteString(h, p)     //nolint:errcheck
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ---------------------------------------------------------------------------
// XXTEA(srun 变体)
//
// 移植自 runtime.js encodeUserInfo 闭包内的 s()/encode()/l() 三个函数。
// 注意:其轮函数与标准 XXTEA 的 MX 不同 ——
//
//	标准:  MX = (A + B) ^ (C + D)
//	srun:  m  = A + (B ^ C) + D
//	A=(z>>>5)^(y<<2)  B=(y>>>3)^(z<<4)  C=(sum^y)  D=(key[(p&3)^e]^z)
//
// 常量掩码(0x86014019|0x183639A0 等)展开后均为 0xFFFFFFFF,即普通 32 位回绕;
// delta 为 0x9E3779B9。正确性由黄金向量测试保证,勿按"标准 XXTEA"改写。
// ---------------------------------------------------------------------------

// strToWords 对应 JS s(a, b):字符串视作 UTF-16 码元序列,每 4 个码元按
// 小端打包为一个 uint32(不足补 0,与 charCodeAt 越界返回 NaN、参与位运算按 0 一致);
// appendLength 时在末尾追加码元总长(加密结果因此含长度字)。
func strToWords(s string, appendLength bool) []uint32 {
	units := utf16.Encode([]rune(s))
	n := (len(units) + 3) / 4
	v := make([]uint32, n)
	for i, u := range units {
		v[i/4] |= uint32(u) << (8 * uint(i%4))
	}
	if appendLength {
		v = append(v, uint32(len(units)))
	}
	return v
}

// xxteaEncrypt 对应 JS encode() 的主循环(v 为明文词组、k 为密钥词组),原地加密。
// v 至少 1 个词(含长度字);k 按 JS 语义补齐到至少 4 词,只用前 4 词。
func xxteaEncrypt(v, k []uint32) []uint32 {
	kk := make([]uint32, 4)
	copy(kk, k) // len(k)>4 时保留原前 4 词;len(k)<4 时补 0

	n := len(v) - 1 // n >= 0
	const delta = uint32(0x9E3779B9)
	q := 6 + 52/(n+1)

	var z = v[n]
	var y uint32
	var m uint32
	var d uint32
	for ; q > 0; q-- {
		d += delta
		e := (d >> 2) & 3
		p := 0
		for ; p < n; p++ {
			y = v[p+1]
			m = (z>>5 ^ y<<2) + ((y>>3 ^ z<<4) ^ (d ^ y)) + (kk[(p&3)^int(e)] ^ z)
			v[p] += m
			z = v[p]
		}
		// p == n 的收尾段(与 JS 循环变量泄漏语义一致)
		y = v[0]
		m = (z>>5 ^ y<<2) + ((y>>3 ^ z<<4) ^ (d ^ y)) + (kk[(p&3)^int(e)] ^ z)
		v[n] += m
		z = v[n]
	}
	return v
}
