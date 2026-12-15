package store

import "github.com/Open-VCS/SourceLab/internal/cijob"

func ciRunnerModel() *cijob.Runner { return &cijob.Runner{} }
func ciJobModel() *cijob.Job       { return &cijob.Job{} }
func ciRepositoryConcurrencyModel() *cijob.RepositoryConcurrency {
	return &cijob.RepositoryConcurrency{}
}

func ciOutputModel() *cijob.Output { return &cijob.Output{} }

func ciPoolRunnerModel() *cijob.PoolRunner { return &cijob.PoolRunner{} }
func ciPoolRunModel() *cijob.PoolRun       { return &cijob.PoolRun{} }

func ciSharedPoolRunnerModel() *cijob.SharedPoolRunner { return &cijob.SharedPoolRunner{} }
func ciPoolShareGrantModel() *cijob.PoolShareGrant     { return &cijob.PoolShareGrant{} }

func ciDAGRunModel() *cijob.DAGRun { return &cijob.DAGRun{} }

func ciPipelineScheduleModel() *cijob.PipelineSchedule { return &cijob.PipelineSchedule{} }

func ciPipelineCacheModel() *cijob.PipelineCacheEntry { return &cijob.PipelineCacheEntry{} }
