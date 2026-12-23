package container

import (
	"context"
	"io"
	"sync"

	"github.com/rs/zerolog/log"
)

// RunSession connects a terminal to a container until either side ends. open gets a
// context that ends with the session, and copyOutput writes the container's output.
func RunSession(ctx context.Context, open func(context.Context) (*ExecSession, error), events ExecEventReader, copyOutput func(io.Reader) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	session, err := open(ctx)
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	wg.Go(func() {
		defer session.Writer.Close()
		defer cancel()
		for {
			event, err := events.ReadEvent()
			if err != nil {
				if err != io.EOF {
					log.Error().Err(err).Msg("error while reading event")
				}
				return
			}

			switch event.Type {
			case "userinput":
				if _, err := session.Writer.Write([]byte(event.Data)); err != nil {
					log.Error().Err(err).Msg("error while writing to container")
					return
				}
			case "resize":
				if err := session.Resize(event.Width, event.Height); err != nil {
					log.Error().Err(err).Msg("error while resizing terminal")
				}
			default:
				log.Warn().Str("type", event.Type).Msg("unknown event type")
			}
		}
	})
	wg.Go(func() {
		defer cancel()
		if err := copyOutput(session.Reader); err != nil {
			log.Error().Err(err).Msg("error while copying container output")
		}
	})
	wg.Wait()
	return nil
}

// CopyRaw is the copyOutput of a stream with no framing of its own.
func CopyRaw(stdout io.Writer) func(io.Reader) error {
	return func(r io.Reader) error {
		_, err := io.Copy(stdout, r)
		return err
	}
}
