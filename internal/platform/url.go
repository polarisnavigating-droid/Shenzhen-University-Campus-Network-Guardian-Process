package platform

import "net/url"

// parseURL 是 url.Parse 的薄封装,便于测试注入。
var parseURL = url.Parse
