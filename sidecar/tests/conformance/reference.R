# Reference values for the statistics conformance suite, from R on R's own datasets.
# run-r.sh runs this in Docker (see Dockerfile) and writes reference.json, which
# tests/test_conformance.py compares the app's results against.
suppressPackageStartupMessages({ library(BayesFactor); library(effectsize); library(car); library(psych); library(jsonlite); library(lme4) })
options(contrasts = c("contr.sum", "contr.poly"))
out <- list()
put <- function(name, ...) out[[name]] <<- list(...)
num <- function(x) unname(as.numeric(x))
bf <- function(b) exp(b@bayesFactor$bf[1])

sleep1 <- sleep$extra[sleep$group == 1]; sleep2 <- sleep$extra[sleep$group == 2]

# t-tests
t <- t.test(mtcars$mpg, mu = 20); d <- cohens_d(mtcars$mpg, mu = 20)
put("ttest_one", t = num(t$statistic), df = num(t$parameter), p = t$p.value, d = d$Cohens_d, d_lo = d$CI_low, d_hi = d$CI_high,
    bf10 = bf(ttestBF(mtcars$mpg, mu = 20)), bf10_greater = bf(ttestBF(mtcars$mpg, mu = 20, nullInterval = c(0, Inf))))
t <- t.test(sleep1, sleep2, paired = TRUE); d <- cohens_d(sleep1 - sleep2)
put("ttest_paired", t = num(t$statistic), df = num(t$parameter), p = t$p.value, dz = d$Cohens_d, dz_lo = d$CI_low, dz_hi = d$CI_high,
    bf10 = bf(ttestBF(sleep1, sleep2, paired = TRUE)), bf10_less = bf(ttestBF(sleep1, sleep2, paired = TRUE, nullInterval = c(-Inf, 0))))
t <- t.test(sleep1, sleep2); d <- cohens_d(sleep1, sleep2)
put("ttest_ind", t = num(t$statistic), df = num(t$parameter), p = t$p.value, d = d$Cohens_d, d_lo = d$CI_low, d_hi = d$CI_high,
    bf10 = bf(ttestBF(sleep1, sleep2)), bf10_less = bf(ttestBF(sleep1, sleep2, nullInterval = c(-Inf, 0))),
    bf10_wide = bf(ttestBF(sleep1, sleep2, rscale = 1)))

# ANOVA
w <- oneway.test(weight ~ group, PlantGrowth); e <- eta_squared(aov(weight ~ group, PlantGrowth), partial = TRUE, alternative = "two.sided")
put("anova_oneway", F = num(w$statistic), df1 = num(w$parameter[1]), df2 = num(w$parameter[2]), p = w$p.value, eta2 = e[[grep("^Eta2", names(e))]], eta2_lo = e$CI_low, eta2_hi = e$CI_high)
m <- lm(breaks ~ wool * tension, warpbreaks); a <- Anova(m, type = 3); e <- eta_squared(a, partial = TRUE, alternative = "two.sided")
put("anova_factorial", F_wool = a["wool", "F value"], p_wool = a["wool", "Pr(>F)"], F_tension = a["tension", "F value"], p_tension = a["tension", "Pr(>F)"],
    F_inter = a["wool:tension", "F value"], p_inter = a["wool:tension", "Pr(>F)"],
    np2_tension = e$Eta2_partial[e$Parameter == "tension"], np2_tension_lo = e$CI_low[e$Parameter == "tension"], np2_tension_hi = e$CI_high[e$Parameter == "tension"])
q <- subset(as.data.frame(CO2), Type == "Quebec"); q$conc <- factor(q$conc); q$Plant <- factor(as.character(q$Plant))
r <- aov(uptake ~ conc + Error(Plant / conc), q); s <- summary(r)[["Error: Plant:conc"]][[1]]; e <- eta_squared(r, partial = TRUE, alternative = "two.sided")
put("rm_anova", F = s["conc", "F value"], df1 = s["conc", "Df"], df2 = s["Residuals", "Df"], p = s["conc", "Pr(>F)"], np2 = e$Eta2_partial[e$Parameter == "conc"],
    np2_lo = e$CI_low[e$Parameter == "conc"], np2_hi = e$CI_high[e$Parameter == "conc"])
# Bayesian ANOVA: anovaBF's default prior (rscaleFixed = 0.5). Two factors need sampling, so many
# iterations and a fixed seed; the one-factor model is a 1-D integral.
set.seed(1)
out$anova_oneway$bf10 <- bf(anovaBF(weight ~ group, PlantGrowth))
out$anova_oneway$bf10_wide <- bf(anovaBF(weight ~ group, PlantGrowth, rscaleFixed = "wide"))
wb <- warpbreaks
full <- lmBF(breaks ~ wool + tension + wool:tension, wb, iterations = 1e6)
out$anova_factorial$bf10 <- bf(full)
out$anova_factorial$bf10_err <- full@bayesFactor$error[1]
top <- function(f) bf(full) / bf(lmBF(f, wb, iterations = 1e6))
out$anova_factorial$bf_wool <- top(breaks ~ tension + wool:tension)
out$anova_factorial$bf_tension <- top(breaks ~ wool + wool:tension)
out$anova_factorial$bf_inter <- top(breaks ~ wool + tension)
mt <- mtcars; mt$am <- factor(mt$am)
a <- Anova(lm(mpg ~ am + wt, mt), type = 2)
put("ancova", F = a["am", "F value"], p = a["am", "Pr(>F)"])

# non-parametric
w <- suppressWarnings(wilcox.test(sleep1, sleep2)); put("mwu", U = num(w$statistic), p = w$p.value, rbc = rank_biserial(sleep1, sleep2)$r_rank_biserial)
w <- suppressWarnings(wilcox.test(sleep1, sleep2, paired = TRUE)); put("wilcoxon", W = num(w$statistic), p = w$p.value, rbc = rank_biserial(sleep1, sleep2, paired = TRUE)$r_rank_biserial)
k <- kruskal.test(Ozone ~ Month, airquality); put("kruskal", H = num(k$statistic), df = num(k$parameter), p = k$p.value,
    eps2 = rank_epsilon_squared(Ozone ~ Month, data = airquality, ci = NULL)$rank_epsilon_squared)
f <- friedman.test(uptake ~ conc | Plant, q); put("friedman", chi2 = num(f$statistic), df = num(f$parameter), p = f$p.value,
    w = kendalls_w(uptake ~ conc | Plant, data = q, ci = NULL)$Kendalls_W)

# categorical
tb <- table(mtcars$cyl, mtcars$gear); c2 <- suppressWarnings(chisq.test(tb, correct = FALSE)); v <- cramers_v(tb, adjust = FALSE, alternative = "two.sided")
put("chi2_indep", chi2 = num(c2$statistic), df = num(c2$parameter), p = c2$p.value, v = v$Cramers_v, v_lo = v$CI_low, v_hi = v$CI_high,
    bf10 = bf(contingencyTableBF(tb, sampleType = "jointMulti")), bf10_a2 = bf(contingencyTableBF(tb, sampleType = "jointMulti", priorConcentration = 2)))
g <- chisq.test(table(mtcars$cyl)); cw <- cohens_w(table(mtcars$cyl), alternative = "two.sided")
put("chi2_gof", chi2 = num(g$statistic), p = g$p.value, w = cw$Cohens_w, w_lo = cw$CI_low, w_hi = cw$CI_high)
tb <- table(mtcars$am, mtcars$vs); fe <- fisher.test(tb)
put("fisher", p = fe$p.value, or = num(fe$estimate), or_lo = fe$conf.int[1], or_hi = fe$conf.int[2], p_greater = fisher.test(tb, alternative = "greater")$p.value)
mc <- mcnemar.test(tb); put("mcnemar", chi2 = num(mc$statistic), p = mc$p.value)
b <- binom.test(sum(mtcars$am == 1), 32); put("binom", p = b$p.value, lo = b$conf.int[1], hi = b$conf.int[2])

# correlation
ct <- cor.test(mtcars$mpg, mtcars$wt)
put("pearson", r = num(ct$estimate), lo = ct$conf.int[1], hi = ct$conf.int[2], p = ct$p.value,
    bf10 = bf(correlationBF(mtcars$mpg, mtcars$wt, rscale = 1)),
    bf10_small = bf(correlationBF(airquality$Ozone[1:30], airquality$Temp[1:30], rscale = 1)),
    bf10_small_greater = bf(correlationBF(airquality$Ozone[1:30], airquality$Temp[1:30], rscale = 1, nullInterval = c(0, 1))))
ct <- suppressWarnings(cor.test(mtcars$mpg, mtcars$wt, method = "spearman", exact = FALSE)); put("spearman", r = num(ct$estimate), p = ct$p.value)
ct <- suppressWarnings(cor.test(mtcars$mpg, mtcars$wt, method = "kendall", exact = FALSE)); put("kendall", r = num(ct$estimate), p = ct$p.value)
rx <- resid(lm(mpg ~ wt, mtcars)); ry <- resid(lm(hp ~ wt, mtcars)); pr <- cor(rx, ry); tt <- pr * sqrt(29 / (1 - pr^2))
put("partial_corr", r = pr, p = 2 * pt(-abs(tt), 29))

# regression
s <- summary(lm(mpg ~ wt + hp, mtcars)); fs <- s$fstatistic
put("linreg", r2 = s$r.squared, adj = s$adj.r.squared, F = num(fs[1]), p = num(pf(fs[1], fs[2], fs[3], lower.tail = FALSE)),
    b_wt = s$coefficients["wt", 1], se_wt = s$coefficients["wt", 2], p_wt = s$coefficients["wt", 4], b_hp = s$coefficients["hp", 1],
    bf10 = num(exp(linearReg.R2stat(32, 2, s$r.squared, rscale = sqrt(2) / 4)[["bf"]])),
    bf10_lm = bf(lmBF(mpg ~ wt + hp, mtcars)))
set.seed(1); ps <- as.matrix(posterior(lmBF(mpg ~ wt + hp, mtcars), iterations = 200000, progress = FALSE))
q <- function(v) num(quantile(ps[, v], c(0.5, 0.025, 0.975)))
out$linreg$post_wt <- q("wt"); out$linreg$post_hp <- q("hp")
# A tight tolerance: at the default, glm reports SEs from its second-to-last iteration (off by about 1e-4).
g <- glm(am ~ wt, binomial, mtcars, control = glm.control(epsilon = 1e-14, maxit = 100)); cg <- summary(g)$coefficients
put("logreg", b_wt = cg["wt", 1], se_wt = cg["wt", 2], p_wt = cg["wt", 4], lr = g$null.deviance - g$deviance,
    p_lr = pchisq(g$null.deviance - g$deviance, 1, lower.tail = FALSE))

# linear mixed models (REML), random intercept, then intercept and slope
cw <- as.data.frame(ChickWeight); cw$Chick <- factor(as.character(cw$Chick))
m1 <- lmer(weight ~ Time + Diet + (1 | Chick), cw, contrasts = list(Diet = "contr.treatment")); v1 <- as.data.frame(VarCorr(m1))
m2 <- lmer(weight ~ Time + (1 + Time | Chick), cw); v2 <- as.data.frame(VarCorr(m2)); c2 <- summary(m2)$coefficients
put("lmm", b_time = fixef(m1)[["Time"]], se_time = summary(m1)$coefficients["Time", 2], b_diet2 = fixef(m1)[["Diet2"]],
    var_int = v1$vcov[1], var_res = v1$vcov[2], se_diet2 = summary(m1)$coefficients["Diet2", 2],
    s_b_time = c2["Time", 1], s_se_time = c2["Time", 2], s_var_int = v2$vcov[1], s_var_slope = v2$vcov[2], s_corr = v2$sdcor[3], s_var_res = v2$vcov[4])

# equivalence, as two one-sided Welch and paired t-tests against raw bounds

put("tost_ind", p_lower = t.test(sleep1, sleep2, mu = -0.9, alternative = "greater")$p.value, p_upper = t.test(sleep1, sleep2, mu = 0.9, alternative = "less")$p.value)
put("tost_paired", p_lower = t.test(sleep1, sleep2, paired = TRUE, mu = -2, alternative = "greater")$p.value, p_upper = t.test(sleep1, sleep2, paired = TRUE, mu = 2, alternative = "less")$p.value)

# bootstrap: BCa interval of a difference in means, resampling within each group
suppressPackageStartupMessages(library(boot))
# on mtcars' weights, which barely tie: on data with many ties (sleep), implementations count
# replicates equal to the estimate differently and the ends move by a step or two.
set.seed(1); bt <- boot(mtcars, function(d, i) { d <- d[i, ]; mean(d$wt[d$am == 0]) - mean(d$wt[d$am == 1]) }, R = 200000, strata = mtcars$am)
# The acceleration as Efron and Tibshirani (1993, eq. 14.39) give it for several samples, which
# scipy uses: jackknife within each group, weighted by 1/n of the group. boot's default pools the
# influence values and ignores the strata.
Lw <- numeric(nrow(mtcars))
for (g in unique(mtcars$am)) {
  i <- which(mtcars$am == g); n <- length(i)
  th <- sapply(i, function(k) bt$statistic(mtcars, setdiff(seq_len(nrow(mtcars)), k)))
  Lw[i] <- (n - 1) * (mean(th) - th) / n
}
bc <- boot.ci(bt, type = "bca", L = Lw)$bca
put("bootstrap", diff = bt$t0, lo = bc[4], hi = bc[5])

# reliability
a <- psych::alpha(attitude[, c("rating", "complaints", "privileges", "learning")], warnings = FALSE)
put("cronbach", alpha = a$total$raw_alpha)
k <- psych::cohen.kappa(cbind(mtcars$am, mtcars$vs)); put("kappa", kappa = k$kappa, lo = k$confid[1, 1], hi = k$confid[1, 3])

# Bayesian repeated measures, ANCOVA and three factors. Here, so the seeds above don't move. The
# subject is a random effect (rscaleRandom 1) and covariates are continuous (rscaleCont √2/4), in
# the null model too. More than one g means sampling, so many iterations.
set.seed(2)
q <- subset(as.data.frame(CO2), Type == "Quebec"); q$conc <- factor(q$conc); q$Plant <- factor(as.character(q$Plant))
out$rm_anova$bf10 <- bf(lmBF(uptake ~ conc + Plant, q, whichRandom = "Plant", iterations = 1e6)) / bf(lmBF(uptake ~ Plant, q, whichRandom = "Plant"))
mt <- mtcars; mt$am <- factor(mt$am)
fa <- lmBF(mpg ~ am + wt, mt, iterations = 1e6)
out$ancova$bf10 <- bf(fa) / bf(lmBF(mpg ~ wt, mt))
out$ancova$bf_wt <- bf(fa) / bf(lmBF(mpg ~ am, mt))
f3 <- lmBF(yield ~ N * P * K, npk, iterations = 1e6)
top3 <- function(f) bf(f3) / bf(lmBF(f, npk, iterations = 1e6))
out$anova3 <- list(bf10 = bf(f3), bf10_err = f3@bayesFactor$error[1],
    bf_N = top3(yield ~ P * K + N:P + N:K + N:P:K), bf_NPK = top3(yield ~ N * P * K - N:P:K), bf_NP = top3(yield ~ N * P * K - N:P))

out[["_versions"]] <- list(R = R.version.string, BayesFactor = format(packageVersion("BayesFactor")), effectsize = format(packageVersion("effectsize")),
                         car = format(packageVersion("car")), boot = format(packageVersion("boot")), psych = format(packageVersion("psych")), lme4 = format(packageVersion("lme4")))
writeLines(toJSON(out, auto_unbox = TRUE, digits = NA, pretty = TRUE), "/out/reference.json")
