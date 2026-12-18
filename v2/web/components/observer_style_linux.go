// Package observerstyle shares the standalone observer styling with the
// attended Linux viewer without loading Next, the BFF or a broker worker.
package observerstyle

import _ "embed"

//go:embed Observer.module.css
var CSS string
