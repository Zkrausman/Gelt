"""Offline inference only. Floats never feed signals, trades or accounting."""
from math import prod, sqrt
from statistics import NormalDist, correlation, fmean, stdev

from paper_daily import b, F


def net(returns):
    return prod(1+r for r in returns)-1


def sharpe(xs):
    sd = stdev(xs)
    return fmean(xs)/sd if sd else None


def hurdle(sharpes, days):
    # Expected maximum under the zero-mean null. Floor cross-trial
    # dispersion at the iid Gaussian sampling standard error.
    trials = len(sharpes)
    if trials == 1:
        return 0
    valid = [s for s in sharpes if s is not None]
    sigma = max(stdev(valid) if len(valid) > 1 else 0, 1/sqrt(days-1))
    z = NormalDist().inv_cdf
    return sigma*(0.4227843351*z(1-1/trials)+0.5772156649*z(1-1/(trials*2.718281828459045)))


def inference(xs, benchmark, trials):
    sr = sharpe(xs)
    if sr is None:
        return None, None
    mean = fmean(xs)
    centered = [x-mean for x in xs]
    sd = sqrt(fmean(x*x for x in centered))
    skew = fmean((x/sd)**3 for x in centered)
    kurt = fmean((x/sd)**4 for x in centered)
    var = 1-skew*sr+(kurt-1)*sr**2/4
    if var <= 0:
        return None, None
    scale = sqrt((len(xs)-1)/var)
    cdf = NormalDist().cdf
    return cdf((sr-benchmark)*scale), min(1., trials*cdf(-sr*scale))


def display(x):
    return None if x is None else round(x, 10)


def qualify(paths, regimes, refs, threshold, trials, fragility, folds):
    returns = [r for r, _ in paths[5]]
    xs = list(map(float, returns))
    dsr, p = inference(xs, threshold, trials)
    turnover = sum(t for _, t in paths[5])*365/len(xs)
    slices = {}
    for label in ("bull", "bear", "chop"):
        rs = [r for r, tag in zip(returns, regimes, strict=True) if tag == label]
        slices[label] = dict(days=len(rs), net=b.display(net(rs)) if rs else None)
    stress = {bp: net(r for r, _ in path) for bp, path in paths.items()}
    ref = refs["50/50"]
    marginal = sqrt(365)*(stdev(ref)-stdev([.9*a+.1*x for a, x in zip(ref, xs, strict=True)]))
    correlations = {k: display(correlation(xs, v)) if stdev(xs) and stdev(v) else None
                    for k, v in refs.items()}
    errors = []
    if fragility == "FRAGILE_SPIKE":
        errors.append("FRAGILE_SPIKE_FLEET_527")
    if dsr is None or dsr < .95:
        errors.append("DSR_UNDEFINED_OR_LT_0.95")
    if p is None or p > .05:
        errors.append("BONFERRONI_UNDEFINED_OR_GT_0.05")
    if turnover > 24:
        errors.append("ANNUAL_TURNOVER_GT_24")
    for bp, value in stress.items():
        if value <= 0:
            errors.append(f"NONPOSITIVE_NET_{bp}BP")
    for k, v in slices.items():
        if not v["days"]:
            errors.append("MISSING_"+k.upper())
    if marginal <= 0:
        errors.append("NO_VOL_REDUCTION")
    if None in correlations.values():
        errors.append("UNDEFINED_CORRELATION")
    fold_net = []
    offset = 0
    for fold in folds:
        end = offset+fold["End"]-fold["Test"]
        fold_net.append(b.display(net(returns[offset:end])))
        offset = end
    if offset != len(xs):
        raise ValueError("misaligned folds")
    return dict(verdict="REJECT" if errors else "PASS_RESEARCH_SCREEN", reasons=errors,
                N_trials=trials, days=len(xs), daily_sharpe=display(sharpe(xs)),
                dsr=display(dsr), bonferroni_p=display(p), prior_robustness=fragility,
                annual_turnover=b.display(turnover), regimes=slices, fold_net=fold_net,
                correlations=correlations, marginal_vol_reduction=display(marginal),
                net_by_slip_bp={str(k): b.display(v) for k, v in stress.items()})
