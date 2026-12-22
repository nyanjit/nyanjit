package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// functionClaims are the registers a function claims outside any one
// block: every Var home of every scope region, and the workspace base when
// the function may not use the stack. Label homes and edge temporaries are
// chosen outside them, since an edge does not know which region's homes
// the code around it holds.
type functionClaims struct {
	varHomes  homeMask
	workspace physReg
	noUse     bool
}

func newFunctionClaims(plan *machine.HomePlan, target machineTarget, stack abi.StackPractice) functionClaims {
	c := functionClaims{workspace: target.WorkspaceRegister(), noUse: stack == abi.StackNoUse}
	if plan != nil {
		for r, reserved := range plan.Reserved {
			if reserved {
				c.varHomes.add(r)
			}
		}
	}
	return c
}

// varHome reports whether some scope region keeps a Var home in r.
func (c *functionClaims) varHome(r physReg) bool { return c.varHomes.contains(r) }

// edgeTemporary reports whether edge code may use r as a temporary into a
// block with the given constant homes.
func (c *functionClaims) edgeTemporary(r physReg, loop *loopConstantHomes) bool {
	return !c.varHomes.contains(r) && !(c.noUse && r == c.workspace) && !loop.reserves(r)
}

// edgeCandidates filters a private register buffer in target order.
// When scratch holds the workspace base, use the first free register instead.
func (c *functionClaims) edgeCandidates(registers []physReg, scratch physReg) ([]physReg, physReg, bool) {
	free := registers[:0]
	for _, r := range registers {
		if c.edgeTemporary(r, nil) {
			free = append(free, r)
		}
	}
	if c.noUse && scratch == c.workspace {
		if len(free) == 0 {
			return nil, scratch, false
		}
		scratch = free[0]
	}
	return free, scratch, true
}

// blockClaims are the registers claimed while one block is allocated: the
// active scope region's Var homes and the block's constant homes. Every
// chooser in the block asks it, through home or holdsResult.
type blockClaims struct {
	plan   *machine.HomePlan
	region int
	loop   *loopConstantHomes
	// held is the region's Var homes and the constant homes, kept beside the
	// allocator instead of a lookup per candidate.
	held homeMask
}

func newBlockClaims(plan *machine.HomePlan, region int, loop *loopConstantHomes) blockClaims {
	c := blockClaims{plan: plan, loop: loop}
	c.enter(region)
	return c
}

// enter switches to the homes of scope region.
func (c *blockClaims) enter(region int) {
	c.region = region
	c.held = homeMask{}
	switch {
	case c.plan == nil:
	case c.plan.ReservedRegions != nil:
		c.held = c.plan.ReservedRegions[region]
	default:
		// A hand-built plan without region masks.
		for r := range 256 {
			if c.plan.RegisterReserved(region, physReg(r)) {
				c.held.add(physReg(r))
			}
		}
	}
	if c.loop != nil {
		for w := range c.held {
			c.held[w] |= c.loop.mask[w]
		}
	}
}

// home reports whether a Var or constant home lives in r.
func (c *blockClaims) home(r physReg) bool { return c.held.contains(r) }

// holdsResult reports whether an instruction's result may be placed in r:
// any register but a home, except allowed, the home the result is about to
// be stored to (-1 for none).
func (c *blockClaims) holdsResult(r physReg, allowed int) bool {
	return !c.home(r) || int(r) == allowed
}

// savedCycleHome permits a call shuffle to borrow only a Var home that
// beforeHomeCall actually spilled and afterHomeCall will restore. A call
// clobber alone does not establish that the value has a backing copy.
func (c *blockClaims) savedCycleHome(r physReg, saved []machine.Home) bool {
	if c.loop.reserves(r) {
		return false
	}
	for _, h := range saved {
		if h.Register == int(r) {
			return true
		}
	}
	return false
}
