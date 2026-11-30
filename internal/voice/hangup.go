package voice

import (
	"errors"

	"github.com/efuturetoday/nocturn/agentkit"
)

// hangUp is how the model ends a conversation, and it is NOT one of the caged tools.
//
// It steers the session rather than reaching into the world, which is a different kind of thing:
// there is nothing here to permit or deny, and a gate check would be asking whether the assistant may
// stop listening to you. It is answered by the driver directly and never enters the ToolSet.
//
// It exists because the alternative endings are both worse manners. Waiting out the silence window
// leaves ten seconds of dead air after "goodbye"; waiting out the budget leaves fifteen minutes of
// an open microphone. A person who says they are done should be taken at their word.
const hangUp = "hang_up"

var hangUpSpec = agentkit.ToolSpec{
	Name: hangUp,
	Description: "End the spoken conversation. Call this when the person has said goodbye, said " +
		"they are done, or otherwise signalled that the exchange is over. The microphone stops " +
		"listening until they say the wake word again.",
}

// errHungUp unwinds Run when the model calls hang_up. It is a normal ending, not a failure, and Run
// converts it back to a nil error — a caller that logged this as a fault would be reporting good
// manners as a bug.
var errHungUp = errors.New("voice: the model hung up")
