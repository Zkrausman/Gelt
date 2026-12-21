package rules

import "errors"

// FoldV4 uses half-open indices. Reserve one forward daily label at fit
// end, then embargo, then a fresh warm-up disjoint from all fit data.
type FoldV4 struct {
	Fit, FitEnd, Warm, Test, End int
}

func WalkV4(days, fit, embargo, warm, test int) ([]FoldV4, error) {
	if days < 1 || days > 1000000 || fit < 1 || fit > days || embargo < 0 || embargo > days || warm < 2 || warm > days || test < 1 || test > days || fit+1+embargo+warm >= days {
		return nil, errors.New("invalid walk boundaries")
	}
	var folds []FoldV4
	for i := 0; i+fit+1+embargo+warm < days; i += test {
		w := i + fit + 1 + embargo
		folds = append(folds, FoldV4{i, i + fit, w, w + warm, min(days, w+warm+test)})
	}
	return folds, nil
}
