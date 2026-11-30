package work

// BlockAttachments shows the item's attachments that no images block of the layout shows.
const BlockAttachments = "attachments"

type attachmentsBlock struct{}

var _ BlockKind = attachmentsBlock{}

func (attachmentsBlock) Name() string { return BlockAttachments }

func (attachmentsBlock) CheckEntry(_ Type, b Block) error {
	if err := noPath(b); err != nil {
		return err
	}
	return plain(b)
}

func (attachmentsBlock) CheckData(Block, any) error { return nil }

func (attachmentsBlock) Shows(b Block) []Shown { return []Shown{{Key: "attachments", Label: b.Label}} }
