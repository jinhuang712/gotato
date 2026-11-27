package profile

import "github.com/jinhuang712/gotato/internal/hostlink"

// The TaskSpec document calls that only the host makes, as it keeps the
// TaskSpec a Session was opened for in the Record and reads it back on every
// build (encodeTaskSpec, decodeTaskSpec), are not part of this package's API
// (decision 048). They are handed to package host through internal/hostlink.
func init() {
	hostlink.EncodeTaskSpec = encodeTaskSpec
	hostlink.DecodeTaskSpec = decodeTaskSpec
}
