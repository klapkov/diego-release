package auctionrunner

import (
	"code.cloudfoundry.org/lager/v3"
	"code.cloudfoundry.org/rep"
)

const LocalityOffset = 1000

type Cell struct {
	logger lager.Logger
	Guid   string
	client rep.Client
	state  rep.CellState
	Index  int

	workToCommit rep.Work
}

func NewCell(logger lager.Logger, guid string, client rep.Client, state rep.CellState) *Cell {
	return &Cell{
		logger:       logger,
		Guid:         guid,
		client:       client,
		state:        state,
		Index:        state.CellIndex,
		workToCommit: rep.Work{CellID: guid},
	}
}

func (c *Cell) StartingContainerCount() int {
	return c.state.StartingContainerCount
}

func (c *Cell) MatchRootFS(rootFS string) bool {
	return c.state.MatchRootFS(rootFS)
}

func (c *Cell) MatchVolumeDrivers(volumeDrivers []string) bool {
	return c.state.MatchVolumeDrivers(volumeDrivers)
}

func (c *Cell) MatchPlacementTags(placementTags []string) bool {
	return c.state.MatchPlacementTags(placementTags)
}

func (c *Cell) State() rep.CellState {
	return c.state
}

// runtimeMemoryOverheadMB is the memory the cell's container runtime adds to
// each memory-limited container. Unlimited containers are not charged, which
// matches the rep's allocation.
func (c *Cell) runtimeMemoryOverheadMB(res *rep.Resource) int32 {
	if res.MemoryMB > 0 && c.state.RuntimeMemoryOverheadMB > 0 {
		return int32(c.state.RuntimeMemoryOverheadMB)
	}
	return 0
}

func (c *Cell) ScoreForLRP(lrp *rep.LRP, startingContainerWeight, binPackFirstFitWeight float64) (float64, error) {
	proxiedLRP := rep.Resource{
		MemoryMB: lrp.Resource.MemoryMB + int32(c.state.ProxyMemoryAllocationMB) + c.runtimeMemoryOverheadMB(&lrp.Resource),
		DiskMB:   lrp.Resource.DiskMB,
		MaxPids:  lrp.Resource.MaxPids,
	}

	err := c.state.ResourceMatch(&proxiedLRP)
	if err != nil {
		return 0, err
	}

	numberOfInstancesWithMatchingProcessGuid := 0
	for i := range c.state.LRPs {
		if c.state.LRPs[i].ProcessGuid == lrp.ProcessGuid {
			numberOfInstancesWithMatchingProcessGuid++
		}
	}

	localityScore := LocalityOffset * numberOfInstancesWithMatchingProcessGuid

	resourceScore := c.state.ComputeScore(&proxiedLRP, startingContainerWeight)

	indexScore := float64(c.Index) * binPackFirstFitWeight

	c.logger.Debug("score-for-lrp", lager.Data{
		"cell-guid":      c.Guid,
		"cell-index":     c.state.CellIndex,
		"locality-score": localityScore,
		"resource-score": resourceScore,
		"index-score":    indexScore,
		"score":          resourceScore + float64(localityScore) + indexScore,
	})
	return resourceScore + float64(localityScore) + indexScore, nil
}

func (c *Cell) ScoreForTask(task *rep.Task, startingContainerWeight float64) (float64, error) {
	resource := task.Resource
	resource.MemoryMB += c.runtimeMemoryOverheadMB(&task.Resource)

	err := c.state.ResourceMatch(&resource)
	if err != nil {
		return 0, err
	}

	localityScore := LocalityOffset * len(c.state.Tasks)
	resourceScore := c.state.ComputeScore(&resource, startingContainerWeight)
	return resourceScore + float64(localityScore), nil
}

func (c *Cell) ReserveLRP(lrp *rep.LRP) error {
	overheadMB := c.runtimeMemoryOverheadMB(&lrp.Resource)
	resource := lrp.Resource
	resource.MemoryMB += overheadMB

	err := c.state.ResourceMatch(&resource)
	if err != nil {
		return err
	}

	c.state.AddLRP(lrp)
	c.state.AvailableResources.MemoryMB -= overheadMB
	c.workToCommit.LRPs = append(c.workToCommit.LRPs, *lrp)
	return nil
}

func (c *Cell) ReserveTask(task *rep.Task) error {
	overheadMB := c.runtimeMemoryOverheadMB(&task.Resource)
	resource := task.Resource
	resource.MemoryMB += overheadMB

	err := c.state.ResourceMatch(&resource)
	if err != nil {
		return err
	}

	c.state.AddTask(task)
	c.state.AvailableResources.MemoryMB -= overheadMB
	c.workToCommit.Tasks = append(c.workToCommit.Tasks, *task)
	return nil
}

func (c *Cell) Commit() rep.Work {
	if len(c.workToCommit.LRPs) == 0 && len(c.workToCommit.Tasks) == 0 {
		return rep.Work{}
	}

	failedWork, err := c.client.Perform(c.logger, c.workToCommit)
	if err != nil {
		c.logger.Error("failed-to-commit", err, lager.Data{"cell-guid": c.Guid})
		//an error may indicate partial failure
		//in this case we don't reschedule work in order to make sure we don't
		//create duplicates of things -- we'll let the converger figure things out for us later
		return rep.Work{}
	}
	return failedWork
}
