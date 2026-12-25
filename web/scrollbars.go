package web

import _ "embed"

// Scrollbars styles the scrollbars of the HTML pages agents write, which the
// runtime serves on their own, outside the app and its stylesheet.
//
//go:embed src/model/scrollbars.css
var Scrollbars string
