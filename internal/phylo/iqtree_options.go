package phylo

import (
	"runtime"
	"strconv"
	"strings"
)

// IQTreeOption describes one IQ-TREE 3 command-line surface. PHgo-owned input,
// output-prefix, redo and thread arguments are represented in the audit but are
// not accepted from the free-form argument field.
type IQTreeOption struct {
	Group         string
	ID            string
	Flag          string
	Label         string
	RequiresValue bool
	Default       string
	Options       []string
	Help          string
	AlwaysEmit    bool
}

type IQTreeParameterGroup struct {
	ID         string
	Label      string
	Parameters []ParameterDefinition
}

func IQTreeMethodDefinition(kind SequenceKind) MethodDefinition {
	parameters := make([]ParameterDefinition, 0, len(IQTreeOptions())+16)
	for _, group := range IQTreeParameterGroups(kind) {
		parameters = append(parameters, sectionParam(group.Label))
		parameters = append(parameters, group.Parameters...)
	}
	return MethodDefinition{
		ID:            string(TreeIQTree3),
		Label:         "Maximum likelihood (IQ-TREE 3; ModelFinder optional)",
		RuntimeMethod: "iqtree3",
		SequenceKinds: []SequenceKind{kind},
		Parameters:    parameters,
	}
}

func IQTreeParameterGroups(kind SequenceKind) []IQTreeParameterGroup {
	labels := map[string]string{
		"core":        "Core inference",
		"checkpoint":  "Checkpoint and reproducibility",
		"partition":   "Partition models",
		"mapping":     "Likelihood and quartet mapping",
		"search":      "Tree search",
		"support":     "Bootstrap, jackknife and branch support",
		"model":       "ModelFinder and substitution models",
		"rates":       "Frequencies, rates and complex models",
		"testing":     "Topology, symmetry and ancestral-state tests",
		"concordance": "Concordance factors",
		"pathogen":    "Pathogen and epidemiological analysis",
		"dating":      "Time-tree reconstruction",
		"output":      "Output and expert controls",
		"advanced":    "Complete command-line passthrough",
	}
	order := []string{"core", "checkpoint", "partition", "mapping", "search", "support", "model", "rates", "testing", "concordance", "pathogen", "dating", "output", "advanced"}
	byGroup := make(map[string][]ParameterDefinition, len(order))
	for _, option := range IQTreeOptions() {
		param := ParameterDefinition{
			ID:         option.ID,
			Label:      option.Label,
			Kind:       ParameterString,
			Default:    option.Default,
			Options:    append([]string(nil), option.Options...),
			Applicable: true,
		}
		if len(option.Options) > 0 {
			param.Kind = ParameterPicklist
		}
		byGroup[option.Group] = append(byGroup[option.Group], param)
	}
	byGroup["core"] = append([]ParameterDefinition{
		readOnlyStringParam("iqtree.inference_algorithm", "Inference algorithm", "Maximum likelihood (ML) tree search"),
	}, byGroup["core"]...)
	groups := make([]IQTreeParameterGroup, 0, len(order))
	for _, id := range order {
		params := byGroup[id]
		if len(params) == 0 {
			continue
		}
		groups = append(groups, IQTreeParameterGroup{ID: id, Label: labels[id], Parameters: params})
	}
	_ = kind // IQ-TREE performs its own sequence-type gating and validation.
	return groups
}

func IQTreeOptionByID(id string) (IQTreeOption, bool) {
	id = strings.TrimSpace(id)
	for _, option := range IQTreeOptions() {
		if option.ID == id {
			return option, true
		}
	}
	return IQTreeOption{}, false
}

func iqValue(group, id, flag, label, defaultValue string, choices ...string) IQTreeOption {
	return IQTreeOption{Group: group, ID: id, Flag: flag, Label: label, RequiresValue: true, Default: defaultValue, Options: choices}
}

func iqRequiredValue(group, id, flag, label, defaultValue string, choices ...string) IQTreeOption {
	option := iqValue(group, id, flag, label, defaultValue, choices...)
	option.AlwaysEmit = true
	return option
}

func iqBool(group, id, flag, label string) IQTreeOption {
	return IQTreeOption{Group: group, ID: id, Flag: flag, Label: label, Options: []string{"Off", "On"}}
}

// iqTreeModelChoices keeps the common automatic workflows and built-in
// substitution models one keystroke away. IQ-TREE model expressions are
// composable, so CUSTOM deliberately remains available for expressions such
// as JTT+F+G4 and user-defined models.
func iqTreeModelChoices() []string {
	return []string{
		"MFP", "MF", "TEST", "TESTONLY",
		"JTT", "LG", "WAG", "Dayhoff", "DCMut", "VT", "Blosum62", "PMB",
		"mtREV", "mtMAM", "mtART", "mtZOA", "mtMet", "mtVer", "mtInv",
		"cpREV", "rtREV", "HIVb", "HIVw", "FLU",
		"GTR", "HKY", "TN", "TNe", "K2P", "K3P", "JC", "F81", "SYM",
		"CUSTOM",
	}
}

// IQTreeOptions is audited against IQ-TREE 3.1.4 utils/tools.cpp::parseArg and
// the official --help output. extra_args is deliberately retained so a newer
// binary's newly introduced or expert-only switches remain reachable before a
// PHgo catalog update.
func IQTreeOptions() []IQTreeOption {
	maxThreads := strconv.Itoa(maxIntRegistry(1, runtime.NumCPU()))
	return []IQTreeOption{
		iqRequiredValue("core", "iqtree.model", "-m", "Model / ModelFinder mode", "MFP", iqTreeModelChoices()...),
		iqValue("core", "iqtree.model_custom", "", "Custom model expression (used when CUSTOM)", ""),
		iqValue("core", "iqtree.seqtype", "--seqtype", "Sequence type", "AUTO", "AUTO", "BIN", "DNA", "AA", "NT2AA", "CODON", "MORPH"),
		iqValue("core", "iqtree.starting_tree", "-t", "Starting tree", "", "", "PARS", "RAND", "FILE"),
		iqValue("core", "iqtree.starting_tree_file", "", "Starting tree file (used when FILE)", ""),
		iqValue("core", "iqtree.outgroup", "-o", "Outgroup taxa (comma separated)", ""),
		iqRequiredValue("core", "iqtree.seed", "--seed", "Random seed", "1"),
		iqValue("core", "iqtree.memory", "--mem", "Maximum RAM (G, M or %)", ""),
		iqValue("core", "iqtree.runs", "--runs", "Independent runs", "1"),
		iqValue("core", "iqtree.epsilon", "--epsilon", "Likelihood epsilon", "0.01"),
		iqValue("core", "iqtree.threads", "-T", "Threads", "AUTO", "AUTO", "1", "2", "4", "8", "16", "32", "64"),
		iqValue("core", "iqtree.threads_max", "--threads-max", "AUTO thread upper bound", maxThreads),
		iqValue("core", "iqtree.fconst", "-fconst", "Add constant patterns", ""),
		iqBool("core", "iqtree.safe", "--safe", "Safe likelihood kernel"),
		iqBool("core", "iqtree.verbose", "--verbose", "Verbose output"),
		iqBool("core", "iqtree.quiet", "--quiet", "Quiet output"),

		iqBool("checkpoint", "iqtree.redo_tree", "--redo-tree", "Restore ModelFinder and redo tree search"),
		iqBool("checkpoint", "iqtree.undo", "--undo", "Revoke finished checkpoint"),
		iqValue("checkpoint", "iqtree.cptime", "--cptime", "Minimum checkpoint interval (seconds)", "60"),

		iqValue("partition", "iqtree.partition_p", "-p", "Edge-linked proportional partition file/directory", ""),
		iqValue("partition", "iqtree.partition_q", "-q", "Edge-linked equal partition file/directory", ""),
		iqValue("partition", "iqtree.partition_Q", "-Q", "Edge-unlinked partition file/directory", ""),
		iqValue("partition", "iqtree.partition_S", "-S", "Separate-tree partition file/directory", ""),
		iqValue("partition", "iqtree.subsample", "--subsample", "Random partition subsample", ""),
		iqValue("partition", "iqtree.subsample_seed", "--subsample-seed", "Partition subsample seed", ""),
		iqValue("partition", "iqtree.merge", "--merge", "Partition merging", "", "", "greedy", "rcluster", "rclusterf"),
		iqValue("partition", "iqtree.merge_model", "--merge-model", "Models used for partition merging", ""),
		iqValue("partition", "iqtree.merge_rate", "--merge-rate", "Rate models used for partition merging", ""),
		iqValue("partition", "iqtree.rcluster", "--rcluster", "rcluster pair percentage", ""),
		iqValue("partition", "iqtree.rclusterf", "--rclusterf", "rclusterf pair percentage", ""),
		iqValue("partition", "iqtree.rcluster_max", "--rcluster-max", "Maximum partition pairs", ""),

		iqValue("mapping", "iqtree.lmap", "--lmap", "Likelihood-mapping quartets", ""),
		iqValue("mapping", "iqtree.lmclust", "--lmclust", "Likelihood-mapping cluster NEXUS", ""),
		iqBool("mapping", "iqtree.quartetlh", "--quartetlh", "Write quartet log-likelihoods"),

		iqValue("search", "iqtree.ninit", "--ninit", "Initial parsimony trees", "100"),
		iqValue("search", "iqtree.ntop", "--ntop", "Top initial trees", "20"),
		iqValue("search", "iqtree.nbest", "--nbest", "Best retained trees", "5"),
		iqValue("search", "iqtree.iterations", "-n", "Fixed search iterations", ""),
		iqValue("search", "iqtree.nstop", "--nstop", "Unsuccessful iterations to stop", "100"),
		iqValue("search", "iqtree.perturb", "--perturb", "Randomized NNI perturbation", "0.5"),
		iqValue("search", "iqtree.radius", "--radius", "Parsimony SPR radius", "6"),
		iqValue("search", "iqtree.constraint", "-g", "Topological constraint tree", ""),
		iqBool("search", "iqtree.allnni", "--allnni", "Thorough NNI search"),
		iqBool("search", "iqtree.fast", "--fast", "FastTree-like search"),
		iqBool("search", "iqtree.polytomy", "--polytomy", "Collapse near-zero branches"),
		iqBool("search", "iqtree.tree_fix", "--tree-fix", "Fix supplied starting tree"),
		iqBool("search", "iqtree.treels", "--treels", "Write locally optimal trees"),
		iqBool("search", "iqtree.show_lh", "--show-lh", "Likelihood only, no optimization"),
		iqBool("search", "iqtree.terrace", "--terrace", "Check phylogenetic terrace"),

		iqValue("support", "iqtree.ufboot", "--ufboot", "Ultrafast bootstrap replicates", ""),
		iqValue("support", "iqtree.ufjack", "--ufjack", "Ultrafast jackknife replicates", ""),
		iqValue("support", "iqtree.boot", "--boot", "Non-parametric bootstrap replicates", ""),
		iqValue("support", "iqtree.jack", "--jack", "Non-parametric jackknife replicates", ""),
		iqValue("support", "iqtree.jack_prop", "--jack-prop", "Jackknife site-removal proportion", "0.5"),
		iqValue("support", "iqtree.sampling", "--sampling", "Partition resampling", "SITE", "SITE", "GENE", "GENESITE"),
		iqBool("support", "iqtree.boot_trees", "--boot-trees", "Write bootstrap trees"),
		iqBool("support", "iqtree.wbtl", "--wbtl", "Write bootstrap trees with lengths"),
		iqValue("support", "iqtree.nmax", "--nmax", "Maximum UFBoot iterations", "1000"),
		iqValue("support", "iqtree.nstep", "--nstep", "UFBoot stopping-rule interval", "100"),
		iqValue("support", "iqtree.bcor", "--bcor", "UFBoot minimum correlation", "0.99"),
		iqValue("support", "iqtree.beps", "--beps", "RELL tie epsilon", "0.5"),
		iqBool("support", "iqtree.bnni", "--bnni", "NNI-optimize UFBoot trees"),
		iqValue("support", "iqtree.bcon", "--bcon", "Bootstrap plus consensus replicates", ""),
		iqValue("support", "iqtree.bonly", "--bonly", "Bootstrap-only replicates", ""),
		iqBool("support", "iqtree.tbe", "--tbe", "Transfer bootstrap expectation"),
		iqValue("support", "iqtree.alrt", "--alrt", "SH-aLRT replicates (0 = parametric)", ""),
		iqBool("support", "iqtree.abayes", "--abayes", "Approximate Bayes support"),
		iqValue("support", "iqtree.lbp", "--lbp", "Local bootstrap replicates", ""),

		iqBool("model", "iqtree.use_nn_model", "--use-nn-model", "Neural-network inference model"),
		iqValue("model", "iqtree.nn_path_model", "--nn-path-model", "Substitution-model ONNX file", ""),
		iqValue("model", "iqtree.nn_path_rates", "--nn-path-rates", "Rate-alpha ONNX file", ""),
		iqValue("model", "iqtree.mset", "--mset", "Restricted model set/program", ""),
		iqValue("model", "iqtree.msub", "--msub", "Amino-acid model source", "", "", "nuclear", "mitochondrial", "chloroplast", "viral"),
		iqValue("model", "iqtree.mfreq", "--mfreq", "State-frequency candidates", ""),
		iqValue("model", "iqtree.mrate", "--mrate", "Rate-heterogeneity candidates", ""),
		iqValue("model", "iqtree.cmin", "--cmin", "Minimum FreeRate categories", "2"),
		iqValue("model", "iqtree.cmax", "--cmax", "Maximum FreeRate categories", "10"),
		iqValue("model", "iqtree.merit", "--merit", "Model-selection criterion", "BIC", "AIC", "AICc", "BIC", "mAIC"),
		iqBool("model", "iqtree.mtree", "--mtree", "Full tree search for every model"),
		iqValue("model", "iqtree.madd", "--madd", "Additional mixture models", ""),
		iqValue("model", "iqtree.mdef", "--mdef", "Model-definition NEXUS file", ""),
		iqBool("model", "iqtree.modelomatic", "--modelomatic", "Modelomatic cross-data model search"),

		iqValue("rates", "iqtree.alpha_min", "--alpha-min", "Minimum Gamma alpha", "0.02"),
		iqBool("rates", "iqtree.gamma_median", "--gamma-median", "Median Gamma approximation"),
		iqBool("rates", "iqtree.rate", "--rate", "Write empirical Bayesian rates"),
		iqBool("rates", "iqtree.mlrate", "--mlrate", "Write maximum-likelihood site rates"),
		iqBool("rates", "iqtree.mix_opt", "--mix-opt", "Optimize mixture weights"),
		iqValue("rates", "iqtree.tree_freq", "--tree-freq", "Site-frequency input tree", ""),
		iqValue("rates", "iqtree.site_freq", "--site-freq", "Site-frequency model file", ""),
		iqBool("rates", "iqtree.freq_max", "--freq-max", "Posterior maximum frequency approximation"),

		iqValue("testing", "iqtree.trees", "--trees", "Candidate trees for topology test", ""),
		iqValue("testing", "iqtree.test", "--test", "Topology-test replicates", ""),
		iqBool("testing", "iqtree.test_weight", "--test-weight", "Weighted KH/SH tests"),
		iqBool("testing", "iqtree.test_au", "--test-au", "Approximately unbiased test"),
		iqValue("testing", "iqtree.au_epsilon", "--au-epsilon", "AU likelihood epsilon", "0.001"),
		iqBool("testing", "iqtree.sitelh", "--sitelh", "Write site log-likelihoods"),
		iqBool("testing", "iqtree.ancestral", "--ancestral", "Ancestral-state reconstruction"),
		iqValue("testing", "iqtree.asr_min", "--asr-min", "Minimum ancestral-state probability", ""),
		iqBool("testing", "iqtree.symtest", "--symtest", "Three symmetry tests"),
		iqBool("testing", "iqtree.symtest_only", "--symtest-only", "Symmetry tests only"),
		iqBool("testing", "iqtree.symtest_remove_bad", "--symtest-remove-bad", "Remove failed-symmetry partitions"),
		iqBool("testing", "iqtree.symtest_remove_good", "--symtest-remove-good", "Remove passed-symmetry partitions"),
		iqValue("testing", "iqtree.symtest_type", "--symtest-type", "Partition symmetry-removal test", "", "", "MAR", "INT"),
		iqValue("testing", "iqtree.symtest_pval", "--symtest-pval", "Symmetry-test p-value cutoff", "0.05"),
		iqBool("testing", "iqtree.symtest_keep_zero", "--symtest-keep-zero", "Keep NA symmetry tests"),

		iqValue("concordance", "iqtree.gcf", "--gcf", "Gene trees for gCF", ""),
		iqBool("concordance", "iqtree.df_tree", "--df-tree", "Write discordant gDF1 trees"),
		iqValue("concordance", "iqtree.scf", "--scf", "Site-CF sampled quartets", ""),
		iqValue("concordance", "iqtree.scfl", "--scfl", "Likelihood site-CF quartets", ""),
		iqBool("concordance", "iqtree.cf_verbose", "--cf-verbose", "Write per-tree/locus CF"),
		iqBool("concordance", "iqtree.cf_quartet", "--cf-quartet", "Write all sampled sCF quartets"),

		iqBool("pathogen", "iqtree.pathogen", "--pathogen", "Automatic CMAPLE pathogen analysis"),
		iqBool("pathogen", "iqtree.pathogen_force", "--pathogen-force", "Force CMAPLE pathogen analysis"),
		iqBool("pathogen", "iqtree.sprta", "--sprta", "Compute SPRTA support"),
		iqBool("pathogen", "iqtree.sprta_zero_branch", "--sprta-zero-branch", "SPRTA for zero-length branches"),
		iqBool("pathogen", "iqtree.sprta_other_places", "--sprta-other-places", "Output alternative SPRs"),

		iqValue("dating", "iqtree.date", "--date", "Tip/node dates file or taxon mode", ""),
		iqValue("dating", "iqtree.date_tip", "--date-tip", "Tip date", ""),
		iqValue("dating", "iqtree.date_root", "--date-root", "Root date", ""),
		iqValue("dating", "iqtree.date_ci", "--date-ci", "Dating confidence replicates", ""),
		iqValue("dating", "iqtree.clock_sd", "--clock-sd", "Relaxed-clock standard deviation", "0.2"),
		iqBool("dating", "iqtree.date_no_outgroup", "--date-no-outgroup", "Exclude outgroup from time tree"),
		iqValue("dating", "iqtree.date_outlier", "--date-outlier", "Date-outlier Z cutoff", ""),
		iqValue("dating", "iqtree.date_options", "--date-options", "Raw LSD2 options", ""),
		iqValue("dating", "iqtree.dating", "--dating", "Dating method", "LSD"),

		iqBool("output", "iqtree.keep_ident", "--keep-ident", "Keep identical sequences"),
		iqBool("output", "iqtree.blfix", "-blfix", "Fix user-tree branch lengths"),
		iqValue("output", "iqtree.blscale", "-blscale", "Scale user-tree branch lengths", ""),
		iqValue("output", "iqtree.blmin", "-blmin", "Minimum optimized branch length", "0.000001"),
		iqValue("output", "iqtree.blmax", "-blmax", "Maximum optimized branch length", "100"),
		iqBool("output", "iqtree.wslr", "-wslr", "Write site likelihoods per rate"),
		iqBool("output", "iqtree.wslm", "-wslm", "Write site likelihoods per mixture"),
		iqBool("output", "iqtree.wslmr", "-wslmr", "Write site likelihoods per mixture/rate"),
		iqBool("output", "iqtree.wspr", "-wspr", "Write site probabilities per rate"),
		iqBool("output", "iqtree.wspm", "-wspm", "Write site probabilities per mixture"),
		iqBool("output", "iqtree.wspmr", "-wspmr", "Write site probabilities per mixture/rate"),
		iqBool("output", "iqtree.partlh", "--partlh", "Write partition log-likelihoods"),
		iqBool("output", "iqtree.no_outfiles", "--no-outfiles", "Suppress auxiliary output files"),
		iqBool("output", "iqtree.eigenlib", "--eigenlib", "Use Eigen3 likelihood library"),
		iqBool("output", "iqtree.alninfo", "-alninfo", "Write alignment-site statistics"),
		iqBool("output", "iqtree.mrbayes", "-mrbayes", "Write MrBayes block template"),

		iqValue("advanced", "iqtree.extra_args", "", "Additional IQ-TREE 3 arguments", ""),
	}
}
