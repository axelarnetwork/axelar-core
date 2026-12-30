package ante

import (
	"fmt"

	"cosmossdk.io/log"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/gogoproto/proto"
	"github.com/rs/zerolog"
)

// LogMsgDecorator logs all messages in blocks
type LogMsgDecorator struct {
	cdc codec.Codec
}

// NewLogMsgDecorator is the constructor for LogMsgDecorator
func NewLogMsgDecorator(cdc codec.Codec) LogMsgDecorator {
	return LogMsgDecorator{cdc: cdc}
}

// AnteHandle logs all messages in blocks
func (d LogMsgDecorator) AnteHandle(ctx sdk.Context, msgs []sdk.Msg, simulate bool, next MessageAnteHandler) (sdk.Context, error) {
	if simulate || ctx.IsCheckTx() || !debugEnabled(logger(ctx)) {
		return next(ctx, msgs, simulate)
	}

	for _, msg := range msgs {
		logger(ctx).Debug(fmt.Sprintf("received message of type %s in block %d: %s",
			proto.MessageName(msg),
			ctx.BlockHeight(),
			d.marshalForLog(msg),
		))
	}

	return next(ctx, msgs, simulate)
}

// marshalForLog renders a message as JSON for logging purposes
func (d LogMsgDecorator) marshalForLog(msg sdk.Msg) string {
	bz, err := d.cdc.MarshalJSON(msg)
	if err != nil {
		return fmt.Sprintf("<unable to marshal message: %s>", err.Error())
	}

	return string(bz)
}

// debugEnabled reports whether the logger would emit a debug message
func debugEnabled(l log.Logger) bool {
	if zl, ok := l.Impl().(*zerolog.Logger); ok {
		return zl.Debug().Enabled()
	}

	// an unknown logger might still print, the nop logger never does
	return l != log.NewNopLogger()
}
