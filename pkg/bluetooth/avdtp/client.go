package avdtp

import "fmt"

type Client struct {
	label byte
}

func (c *Client) Ask(signal byte, data ...byte) Message {
	c.label = (c.label + 1) & 0x0f
	return Message{Label: c.label, Type: Command, Signal: signal, Data: data}
}

func (c *Client) Answers(m Message) bool { return m.Type != Command && m.Label == c.label }

func Configure(remote, local byte, codec SBC, delays bool) []byte {
	caps := capabilities(codec)
	if delays {
		caps = append(caps, Capability{Category: CatDelayReporting})
	}
	return append([]byte{AddressTo(remote), AddressTo(local)}, MarshalCapabilities(caps)...)
}

func first(have byte, order ...byte) byte {
	for _, o := range order {
		if have&o != 0 {
			return o
		}
	}
	return 0
}

func Choose(theirs, ours SBC) (SBC, error) {
	chosen := SBC{
		Rates: first(theirs.Rates&ours.Rates, Rate48000, Rate44100, Rate32000, Rate16000),
		Channels: first(
			theirs.Channels&ours.Channels,
			ChannelJointStereo,
			ChannelStereo,
			ChannelDualChannel,
			ChannelMono,
		),
		Blocks:     first(theirs.Blocks&ours.Blocks, Block16, Block12, Block8, Block4),
		Subbands:   first(theirs.Subbands&ours.Subbands, Subbands8, Subbands4),
		Allocation: first(theirs.Allocation&ours.Allocation, AllocationLoudness, AllocationSNR),
		MinBitpool: max(theirs.MinBitpool, ours.MinBitpool),
		MaxBitpool: min(theirs.MaxBitpool, ours.MaxBitpool),
	}
	if !chosen.Chosen() {
		return SBC{}, fmt.Errorf("avdtp: nothing in common with %+v", theirs)
	}
	if chosen.MinBitpool > chosen.MaxBitpool {
		return SBC{}, fmt.Errorf("avdtp: bitpools %d-%d and %d-%d do not overlap",
			theirs.MinBitpool, theirs.MaxBitpool, ours.MinBitpool, ours.MaxBitpool)
	}
	return chosen, nil
}
