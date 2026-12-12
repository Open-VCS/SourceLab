package store

import "github.com/Open-VCS/VersionLab/internal/cijob"

func ciRunnerModel() *cijob.Runner { return &cijob.Runner{} }
func ciJobModel() *cijob.Job       { return &cijob.Job{} }
func ciOutputModel() *cijob.Output { return &cijob.Output{} }

func ciPoolRunnerModel() *cijob.PoolRunner { return &cijob.PoolRunner{} }
func ciPoolRunModel() *cijob.PoolRun       { return &cijob.PoolRun{} }

func ciSharedPoolRunnerModel() *cijob.SharedPoolRunner { return &cijob.SharedPoolRunner{} }
func ciPoolShareGrantModel() *cijob.PoolShareGrant     { return &cijob.PoolShareGrant{} }
