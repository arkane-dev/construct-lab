# R for the statistics conformance suite: run-r.sh builds this and runs reference.R in it.
FROM rocker/r-ver:4.4.2
RUN Rscript -e 'install.packages(c("BayesFactor", "effectsize", "car", "psych", "jsonlite", "lme4"))' \
 && Rscript -e 'for (p in c("BayesFactor", "effectsize", "car", "psych", "jsonlite", "lme4")) library(p, character.only = TRUE)'
