package describe

import (
	"fmt"

	"github.com/qlustered/qctl/internal/pkg/jsonnum"
	"github.com/spf13/cobra"
)

// writeYAMLWithFooter encodes doc as a YAML document and appends footer to the
// same stream. The encoder is closed on the error path too.
//
// footer is written verbatim, so it carries its own leading newline and its own
// comment markers. An empty footer writes nothing.
func writeYAMLWithFooter(cmd *cobra.Command, doc interface{}, footer string) error {
	encoder := jsonnum.NewYAMLEncoder(cmd.OutOrStdout())
	encoder.SetIndent(2)
	if err := encoder.Encode(doc); err != nil {
		encoder.Close()
		return err
	}
	if err := encoder.Close(); err != nil {
		return err
	}
	fmt.Fprint(cmd.OutOrStdout(), footer)
	return nil
}
