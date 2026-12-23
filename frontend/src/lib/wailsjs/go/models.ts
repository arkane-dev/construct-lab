export namespace llm {
	
	export class Config {
	    id: string;
	    kind: string;
	    name: string;
	    apiKey?: string;
	    baseURL?: string;
	    region?: string;
	    profile?: string;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.apiKey = source["apiKey"];
	        this.baseURL = source["baseURL"];
	        this.region = source["region"];
	        this.profile = source["profile"];
	    }
	}
	export class Message {
	    role: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new Message(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.text = source["text"];
	    }
	}
	export class Model {
	    id: string;
	    name: string;
	    vendor?: string;
	
	    static createFrom(source: any = {}) {
	        return new Model(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.vendor = source["vendor"];
	    }
	}
	export class Request {
	    model: string;
	    system?: string;
	    messages: Message[];
	    maxTokens?: number;
	
	    static createFrom(source: any = {}) {
	        return new Request(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model = source["model"];
	        this.system = source["system"];
	        this.messages = this.convertValues(source["messages"], Message);
	        this.maxTokens = source["maxTokens"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace main {
	
	export class AnalysisPlan {
	    exclusions: string;
	    missing: string;
	    assumptions: string;
	    correction: string;
	    blind: string[];
	
	    static createFrom(source: any = {}) {
	        return new AnalysisPlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.exclusions = source["exclusions"];
	        this.missing = source["missing"];
	        this.assumptions = source["assumptions"];
	        this.correction = source["correction"];
	        this.blind = source["blind"];
	    }
	}
	export class AnalysisRecord {
	    runId: string;
	    name: string;
	    test: string;
	    testName: string;
	    dataset: string;
	    outcome: string;
	    predictors: string[];
	    time: string;
	    p?: number;
	    effect: string;
	    effectValue?: number;
	    bf10?: number;
	    text: string;
	    plan: string;
	    planChanged: boolean;
	    commit: string;
	    script: string;
	    status: string;
	    hypothesis: string;
	    notes: string[];
	    n?: number;
	    dropped: string;
	    deleted: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AnalysisRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.runId = source["runId"];
	        this.name = source["name"];
	        this.test = source["test"];
	        this.testName = source["testName"];
	        this.dataset = source["dataset"];
	        this.outcome = source["outcome"];
	        this.predictors = source["predictors"];
	        this.time = source["time"];
	        this.p = source["p"];
	        this.effect = source["effect"];
	        this.effectValue = source["effectValue"];
	        this.bf10 = source["bf10"];
	        this.text = source["text"];
	        this.plan = source["plan"];
	        this.planChanged = source["planChanged"];
	        this.commit = source["commit"];
	        this.script = source["script"];
	        this.status = source["status"];
	        this.hypothesis = source["hypothesis"];
	        this.notes = source["notes"];
	        this.n = source["n"];
	        this.dropped = source["dropped"];
	        this.deleted = source["deleted"];
	    }
	}
	export class AnalysisSpec {
	    test: string;
	    outcome: string;
	    predictors: string[];
	    covariates: string[];
	    subject: string;
	    sided: string;
	    alpha: number;
	    framework: string;
	    prior_scale: number;
	    options: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new AnalysisSpec(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.test = source["test"];
	        this.outcome = source["outcome"];
	        this.predictors = source["predictors"];
	        this.covariates = source["covariates"];
	        this.subject = source["subject"];
	        this.sided = source["sided"];
	        this.alpha = source["alpha"];
	        this.framework = source["framework"];
	        this.prior_scale = source["prior_scale"];
	        this.options = source["options"];
	    }
	}
	export class AnalysisRun {
	    record: AnalysisRecord;
	    spec: AnalysisSpec;
	    result: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new AnalysisRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.record = this.convertValues(source["record"], AnalysisRecord);
	        this.spec = this.convertValues(source["spec"], AnalysisSpec);
	        this.result = source["result"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class AppInfo {
	    name: string;
	    version: string;
	    goVersion: string;
	    os: string;
	    arch: string;
	    hostname: string;
	    cpus: number;
	
	    static createFrom(source: any = {}) {
	        return new AppInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.version = source["version"];
	        this.goVersion = source["goVersion"];
	        this.os = source["os"];
	        this.arch = source["arch"];
	        this.hostname = source["hostname"];
	        this.cpus = source["cpus"];
	    }
	}
	export class ArtifactEntry {
	    path: string;
	    dir: boolean;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new ArtifactEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.dir = source["dir"];
	        this.size = source["size"];
	    }
	}
	export class BiberStatus {
	    ready: boolean;
	    path: string;
	    source: string;
	    version: string;
	    canFetch: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BiberStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ready = source["ready"];
	        this.path = source["path"];
	        this.source = source["source"];
	        this.version = source["version"];
	        this.canFetch = source["canFetch"];
	    }
	}
	export class CiteSuggestion {
	    key: string;
	    title: string;
	    year: number;
	
	    static createFrom(source: any = {}) {
	        return new CiteSuggestion(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.title = source["title"];
	        this.year = source["year"];
	    }
	}
	export class CiteUse {
	    key: string;
	    file: string;
	    line: number;
	    col: number;
	    suggest: CiteSuggestion[];
	
	    static createFrom(source: any = {}) {
	        return new CiteUse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.file = source["file"];
	        this.line = source["line"];
	        this.col = source["col"];
	        this.suggest = this.convertValues(source["suggest"], CiteSuggestion);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Citations {
	    bib: string;
	    added: string[];
	    unknown: CiteUse[];
	    library: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Citations(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bib = source["bib"];
	        this.added = source["added"];
	        this.unknown = this.convertValues(source["unknown"], CiteUse);
	        this.library = source["library"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TexProblem {
	    level: string;
	    file: string;
	    line: number;
	    message: string;
	    fix?: string;
	
	    static createFrom(source: any = {}) {
	        return new TexProblem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.level = source["level"];
	        this.file = source["file"];
	        this.line = source["line"];
	        this.message = source["message"];
	        this.fix = source["fix"];
	    }
	}
	export class BuildResult {
	    ok: boolean;
	    main: string;
	    pdf: string;
	    mod: number;
	    seconds: number;
	    offline: boolean;
	    problems: TexProblem[];
	    output: string;
	    cites: Citations;
	
	    static createFrom(source: any = {}) {
	        return new BuildResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.main = source["main"];
	        this.pdf = source["pdf"];
	        this.mod = source["mod"];
	        this.seconds = source["seconds"];
	        this.offline = source["offline"];
	        this.problems = this.convertValues(source["problems"], TexProblem);
	        this.output = source["output"];
	        this.cites = this.convertValues(source["cites"], Citations);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class Cluster {
	    id: string;
	    name: string;
	    host: string;
	    port: number;
	    keyFile: string;
	    workDir: string;
	    partition: string;
	    account: string;
	    setup: string;
	
	    static createFrom(source: any = {}) {
	        return new Cluster(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.keyFile = source["keyFile"];
	        this.workDir = source["workDir"];
	        this.partition = source["partition"];
	        this.account = source["account"];
	        this.setup = source["setup"];
	    }
	}
	export class ClusterCheck {
	    home: string;
	    arch: string;
	    slurm: string;
	    partitions: string[];
	    uv: string;
	    python: string;
	    problems: string[];
	
	    static createFrom(source: any = {}) {
	        return new ClusterCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.home = source["home"];
	        this.arch = source["arch"];
	        this.slurm = source["slurm"];
	        this.partitions = source["partitions"];
	        this.uv = source["uv"];
	        this.python = source["python"];
	        this.problems = source["problems"];
	    }
	}
	export class DataCheckFile {
	    path: string;
	    size: number;
	    hash: string;
	    now: string;
	    copy: string;
	
	    static createFrom(source: any = {}) {
	        return new DataCheckFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.size = source["size"];
	        this.hash = source["hash"];
	        this.now = source["now"];
	        this.copy = source["copy"];
	    }
	}
	export class DataCheck {
	    tag: string;
	    folder: string;
	    files: DataCheckFile[];
	    note: string;
	
	    static createFrom(source: any = {}) {
	        return new DataCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tag = source["tag"];
	        this.folder = source["folder"];
	        this.files = this.convertValues(source["files"], DataCheckFile);
	        this.note = source["note"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class DataCopySettings {
	    kind: string;
	    folder: string;
	
	    static createFrom(source: any = {}) {
	        return new DataCopySettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.folder = source["folder"];
	    }
	}
	export class DataFile {
	    path: string;
	    size: number;
	    mod: number;
	    hash?: string;
	
	    static createFrom(source: any = {}) {
	        return new DataFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.size = source["size"];
	        this.mod = source["mod"];
	        this.hash = source["hash"];
	    }
	}
	export class DataFileEntry {
	    path: string;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new DataFileEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.size = source["size"];
	    }
	}
	export class DataSource {
	    kind: string;
	    path: string;
	    sheet: string;
	    experiments: string[];
	    filter: string;
	
	    static createFrom(source: any = {}) {
	        return new DataSource(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.path = source["path"];
	        this.sheet = source["sheet"];
	        this.experiments = source["experiments"];
	        this.filter = source["filter"];
	    }
	}
	export class DataStep {
	    kind: string;
	    target: string;
	    expr: string;
	    source: string;
	    rules: string[][];
	    otherwise: string;
	    variables: string[];
	    dataset: string;
	    on: string[];
	    how: string;
	    key: string;
	    values: string[];
	    reason: string;
	    off: boolean;
	    with?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new DataStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.target = source["target"];
	        this.expr = source["expr"];
	        this.source = source["source"];
	        this.rules = source["rules"];
	        this.otherwise = source["otherwise"];
	        this.variables = source["variables"];
	        this.dataset = source["dataset"];
	        this.on = source["on"];
	        this.how = source["how"];
	        this.key = source["key"];
	        this.values = source["values"];
	        this.reason = source["reason"];
	        this.off = source["off"];
	        this.with = source["with"];
	    }
	}
	export class VarSummary {
	    valid: number;
	    missing: number;
	    mean?: number;
	    sd?: number;
	    min?: number;
	    max?: number;
	    distinct?: number;
	    top?: any[][];
	
	    static createFrom(source: any = {}) {
	        return new VarSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.valid = source["valid"];
	        this.missing = source["missing"];
	        this.mean = source["mean"];
	        this.sd = source["sd"];
	        this.min = source["min"];
	        this.max = source["max"];
	        this.distinct = source["distinct"];
	        this.top = source["top"];
	    }
	}
	export class StepResult {
	    rows_before: number;
	    rows_after: number;
	    error: string;
	    skipped: boolean;
	
	    static createFrom(source: any = {}) {
	        return new StepResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rows_before = source["rows_before"];
	        this.rows_after = source["rows_after"];
	        this.error = source["error"];
	        this.skipped = source["skipped"];
	    }
	}
	export class DataView {
	    columns: string[];
	    rows: any[][];
	    total: number;
	    matched: number;
	    raw_total: number;
	    steps: StepResult[];
	    summaries: Record<string, VarSummary>;
	    blinded: string[];
	
	    static createFrom(source: any = {}) {
	        return new DataView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.columns = source["columns"];
	        this.rows = source["rows"];
	        this.total = source["total"];
	        this.matched = source["matched"];
	        this.raw_total = source["raw_total"];
	        this.steps = this.convertValues(source["steps"], StepResult);
	        this.summaries = this.convertValues(source["summaries"], VarSummary, true);
	        this.blinded = source["blinded"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DataViewOpts {
	    sort: string;
	    desc: boolean;
	    search: string;
	
	    static createFrom(source: any = {}) {
	        return new DataViewOpts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sort = source["sort"];
	        this.desc = source["desc"];
	        this.search = source["search"];
	    }
	}
	export class Variable {
	    name: string;
	    label: string;
	    type: string;
	    level: string;
	    guessed: boolean;
	    values: Record<string, string>;
	    missing: string[];
	
	    static createFrom(source: any = {}) {
	        return new Variable(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.label = source["label"];
	        this.type = source["type"];
	        this.level = source["level"];
	        this.guessed = source["guessed"];
	        this.values = source["values"];
	        this.missing = source["missing"];
	    }
	}
	export class Dataset {
	    name: string;
	    source: DataSource;
	    note: string;
	    variables: Variable[];
	    steps: DataStep[];
	
	    static createFrom(source: any = {}) {
	        return new Dataset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.source = this.convertValues(source["source"], DataSource);
	        this.note = source["note"];
	        this.variables = this.convertValues(source["variables"], Variable);
	        this.steps = this.convertValues(source["steps"], DataStep);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DatasetInfo {
	    name: string;
	    source: string;
	    steps: number;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new DatasetInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.source = source["source"];
	        this.steps = source["steps"];
	        this.error = source["error"];
	    }
	}
	export class Deviation {
	    where: string;
	    what: string;
	    why: string;
	    said: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Deviation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.where = source["where"];
	        this.what = source["what"];
	        this.why = source["why"];
	        this.said = source["said"];
	    }
	}
	export class PackageChange {
	    name: string;
	    then: string;
	    now: string;
	
	    static createFrom(source: any = {}) {
	        return new PackageChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.then = source["then"];
	        this.now = source["now"];
	    }
	}
	export class Drift {
	    dataRecorded: boolean;
	    changed: string[];
	    added: string[];
	    removed: string[];
	    packages: PackageChange[];
	    packagesOk: boolean;
	    python: string[];
	
	    static createFrom(source: any = {}) {
	        return new Drift(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dataRecorded = source["dataRecorded"];
	        this.changed = source["changed"];
	        this.added = source["added"];
	        this.removed = source["removed"];
	        this.packages = this.convertValues(source["packages"], PackageChange);
	        this.packagesOk = source["packagesOk"];
	        this.python = source["python"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EPSResult {
	    converted: string[];
	    edited: string[];
	
	    static createFrom(source: any = {}) {
	        return new EPSResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.converted = source["converted"];
	        this.edited = source["edited"];
	    }
	}
	export class ExperimentSummary {
	    experiment_id: string;
	    name: string;
	    artifact_location: string;
	    lifecycle_stage: string;
	    last_update_time: number;
	    creation_time: number;
	    tags?: tracking.Tag[];
	    runs: number;
	
	    static createFrom(source: any = {}) {
	        return new ExperimentSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.experiment_id = source["experiment_id"];
	        this.name = source["name"];
	        this.artifact_location = source["artifact_location"];
	        this.lifecycle_stage = source["lifecycle_stage"];
	        this.last_update_time = source["last_update_time"];
	        this.creation_time = source["creation_time"];
	        this.tags = this.convertValues(source["tags"], tracking.Tag);
	        this.runs = source["runs"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileEntry {
	    name: string;
	    path: string;
	    dir: boolean;
	    size: number;
	    mod: number;
	
	    static createFrom(source: any = {}) {
	        return new FileEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.dir = source["dir"];
	        this.size = source["size"];
	        this.mod = source["mod"];
	    }
	}
	export class FileText {
	    path: string;
	    text: string;
	    mod: number;
	    size: number;
	    binary: boolean;
	    tooBig: boolean;
	    encoding?: string;
	
	    static createFrom(source: any = {}) {
	        return new FileText(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.text = source["text"];
	        this.mod = source["mod"];
	        this.size = source["size"];
	        this.binary = source["binary"];
	        this.tooBig = source["tooBig"];
	        this.encoding = source["encoding"];
	    }
	}
	export class GitInfo {
	    repo: boolean;
	    branch: string;
	    commit: string;
	    remote: string;
	    url: string;
	    tracking: boolean;
	    changes: number;
	    data: number;
	    ahead: number;
	    behind: number;
	    synced: boolean;
	
	    static createFrom(source: any = {}) {
	        return new GitInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.repo = source["repo"];
	        this.branch = source["branch"];
	        this.commit = source["commit"];
	        this.remote = source["remote"];
	        this.url = source["url"];
	        this.tracking = source["tracking"];
	        this.changes = source["changes"];
	        this.data = source["data"];
	        this.ahead = source["ahead"];
	        this.behind = source["behind"];
	        this.synced = source["synced"];
	    }
	}
	export class Hypothesis {
	    id: string;
	    statement: string;
	    outcome: string;
	    predictors: string[];
	    test: string;
	    sided: string;
	    alpha: number;
	    sesoi: number;
	    framework: string;
	    priorScale: number;
	    bfThreshold: number;
	    dataset: string;
	    covariates: string[];
	    subject: string;
	    options: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new Hypothesis(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.statement = source["statement"];
	        this.outcome = source["outcome"];
	        this.predictors = source["predictors"];
	        this.test = source["test"];
	        this.sided = source["sided"];
	        this.alpha = source["alpha"];
	        this.sesoi = source["sesoi"];
	        this.framework = source["framework"];
	        this.priorScale = source["priorScale"];
	        this.bfThreshold = source["bfThreshold"];
	        this.dataset = source["dataset"];
	        this.covariates = source["covariates"];
	        this.subject = source["subject"];
	        this.options = source["options"];
	    }
	}
	export class SeqLook {
	    runId: string;
	    n: number;
	    t: number;
	    p: number;
	    nominalP: number;
	    crossed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SeqLook(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.runId = source["runId"];
	        this.n = source["n"];
	        this.t = source["t"];
	        this.p = source["p"];
	        this.nominalP = source["nominalP"];
	        this.crossed = source["crossed"];
	    }
	}
	export class HypothesisResult {
	    id: string;
	    statement: string;
	    testName: string;
	    framework: string;
	    alpha: number;
	    bfThreshold: number;
	    run?: AnalysisRecord;
	    looks: number;
	    look?: AnalysisRecord;
	    repeats: number;
	    p?: number;
	    pAdjusted?: number;
	    bf10?: number;
	    verdict: string;
	    notes: string[];
	    sequential?: SeqLook[];
	
	    static createFrom(source: any = {}) {
	        return new HypothesisResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.statement = source["statement"];
	        this.testName = source["testName"];
	        this.framework = source["framework"];
	        this.alpha = source["alpha"];
	        this.bfThreshold = source["bfThreshold"];
	        this.run = this.convertValues(source["run"], AnalysisRecord);
	        this.looks = source["looks"];
	        this.look = this.convertValues(source["look"], AnalysisRecord);
	        this.repeats = source["repeats"];
	        this.p = source["p"];
	        this.pAdjusted = source["pAdjusted"];
	        this.bf10 = source["bf10"];
	        this.verdict = source["verdict"];
	        this.notes = source["notes"];
	        this.sequential = this.convertValues(source["sequential"], SeqLook);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Resources {
	    partition: string;
	    time: string;
	    nodes: number;
	    cpus: number;
	    mem: string;
	    gpus: number;
	    extra: string;
	
	    static createFrom(source: any = {}) {
	        return new Resources(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.partition = source["partition"];
	        this.time = source["time"];
	        this.nodes = source["nodes"];
	        this.cpus = source["cpus"];
	        this.mem = source["mem"];
	        this.gpus = source["gpus"];
	        this.extra = source["extra"];
	    }
	}
	export class Launch {
	    id: string;
	    script: string;
	    args: string[];
	    dir: string;
	    from: string;
	    python: string;
	    commit?: string;
	    dirty: boolean;
	    started: number;
	    ended: number;
	    state: string;
	    exitCode: number;
	    note?: string;
	    dataFiles: number;
	    dataBytes: number;
	    runs: string[];
	    cluster?: string;
	    clusterName?: string;
	    resources?: Resources;
	    jobId?: string;
	    remoteDir?: string;
	    logOffset?: number;
	    outputs?: number;
	
	    static createFrom(source: any = {}) {
	        return new Launch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.script = source["script"];
	        this.args = source["args"];
	        this.dir = source["dir"];
	        this.from = source["from"];
	        this.python = source["python"];
	        this.commit = source["commit"];
	        this.dirty = source["dirty"];
	        this.started = source["started"];
	        this.ended = source["ended"];
	        this.state = source["state"];
	        this.exitCode = source["exitCode"];
	        this.note = source["note"];
	        this.dataFiles = source["dataFiles"];
	        this.dataBytes = source["dataBytes"];
	        this.runs = source["runs"];
	        this.cluster = source["cluster"];
	        this.clusterName = source["clusterName"];
	        this.resources = this.convertValues(source["resources"], Resources);
	        this.jobId = source["jobId"];
	        this.remoteDir = source["remoteDir"];
	        this.logOffset = source["logOffset"];
	        this.outputs = source["outputs"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Lock {
	    version: number;
	    time: string;
	    hash: string;
	    reason?: string;
	    author: string;
	    dataSeen: string;
	    data: DataFile[];
	    recipes?: DataFile[];
	    tag: string;
	    pushed?: string;
	    pushedTo?: string;
	    pushErr?: string;
	    osfUrl?: string;
	    copiedTo?: string;
	    copied?: string;
	    copyErr?: string;
	    ots?: string;
	
	    static createFrom(source: any = {}) {
	        return new Lock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.time = source["time"];
	        this.hash = source["hash"];
	        this.reason = source["reason"];
	        this.author = source["author"];
	        this.dataSeen = source["dataSeen"];
	        this.data = this.convertValues(source["data"], DataFile);
	        this.recipes = this.convertValues(source["recipes"], DataFile);
	        this.tag = source["tag"];
	        this.pushed = source["pushed"];
	        this.pushedTo = source["pushedTo"];
	        this.pushErr = source["pushErr"];
	        this.osfUrl = source["osfUrl"];
	        this.copiedTo = source["copiedTo"];
	        this.copied = source["copied"];
	        this.copyErr = source["copyErr"];
	        this.ots = source["ots"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LogChunk {
	    text: string;
	    offset: number;
	    state: string;
	
	    static createFrom(source: any = {}) {
	        return new LogChunk(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.offset = source["offset"];
	        this.state = source["state"];
	    }
	}
	export class LspInfo {
	    id: string;
	    root: string;
	    python: string;
	
	    static createFrom(source: any = {}) {
	        return new LspInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.root = source["root"];
	        this.python = source["python"];
	    }
	}
	export class OSFDraft {
	    id: string;
	    url: string;
	    template: string;
	    filled: number;
	    left: string[];
	
	    static createFrom(source: any = {}) {
	        return new OSFDraft(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.url = source["url"];
	        this.template = source["template"];
	        this.filled = source["filled"];
	        this.left = source["left"];
	    }
	}
	
	export class PaperTemplate {
	    id: string;
	    name: string;
	    note: string;
	
	    static createFrom(source: any = {}) {
	        return new PaperTemplate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.note = source["note"];
	    }
	}
	export class PaperMain {
	    path: string;
	    folder: string;
	    shared: boolean;
	    pdf: string;
	    mod: number;
	
	    static createFrom(source: any = {}) {
	        return new PaperMain(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.folder = source["folder"];
	        this.shared = source["shared"];
	        this.pdf = source["pdf"];
	        this.mod = source["mod"];
	    }
	}
	export class TectonicStatus {
	    ready: boolean;
	    path: string;
	    source: string;
	    version: string;
	    canFetch: boolean;
	    warmed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TectonicStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ready = source["ready"];
	        this.path = source["path"];
	        this.source = source["source"];
	        this.version = source["version"];
	        this.canFetch = source["canFetch"];
	        this.warmed = source["warmed"];
	    }
	}
	export class PaperState {
	    tectonic: TectonicStatus;
	    biber: BiberStatus;
	    usesBiber: boolean;
	    mains: PaperMain[];
	    templates: PaperTemplate[];
	
	    static createFrom(source: any = {}) {
	        return new PaperState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tectonic = this.convertValues(source["tectonic"], TectonicStatus);
	        this.biber = this.convertValues(source["biber"], BiberStatus);
	        this.usesBiber = source["usesBiber"];
	        this.mains = this.convertValues(source["mains"], PaperMain);
	        this.templates = this.convertValues(source["templates"], PaperTemplate);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PaperImport {
	    files: string[];
	    converted: string[];
	    state: PaperState;
	
	    static createFrom(source: any = {}) {
	        return new PaperImport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = source["files"];
	        this.converted = source["converted"];
	        this.state = this.convertValues(source["state"], PaperState);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class Sample {
	    n: number;
	    unit: string;
	    perGroup: boolean;
	    rationale: string;
	    stopping: string;
	    maxN: number;
	    spending: string;
	
	    static createFrom(source: any = {}) {
	        return new Sample(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.n = source["n"];
	        this.unit = source["unit"];
	        this.perGroup = source["perGroup"];
	        this.rationale = source["rationale"];
	        this.stopping = source["stopping"];
	        this.maxN = source["maxN"];
	        this.spending = source["spending"];
	    }
	}
	export class Study {
	    title: string;
	    question: string;
	    design: string;
	    dataStatus: string;
	    dataNote: string;
	
	    static createFrom(source: any = {}) {
	        return new Study(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.question = source["question"];
	        this.design = source["design"];
	        this.dataStatus = source["dataStatus"];
	        this.dataNote = source["dataNote"];
	    }
	}
	export class Plan {
	    study: Study;
	    hypotheses: Hypothesis[];
	    sample: Sample;
	    analysis: AnalysisPlan;
	    exploratory: string;
	    other: string;
	
	    static createFrom(source: any = {}) {
	        return new Plan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.study = this.convertValues(source["study"], Study);
	        this.hypotheses = this.convertValues(source["hypotheses"], Hypothesis);
	        this.sample = this.convertValues(source["sample"], Sample);
	        this.analysis = this.convertValues(source["analysis"], AnalysisPlan);
	        this.exploratory = source["exploratory"];
	        this.other = source["other"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PlanChange {
	    field: string;
	    from: string;
	    to: string;
	
	    static createFrom(source: any = {}) {
	        return new PlanChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.field = source["field"];
	        this.from = source["from"];
	        this.to = source["to"];
	    }
	}
	export class PlanState {
	    plan: Plan;
	    exists: boolean;
	    error: string;
	    hash: string;
	    locks: Lock[];
	    changed: boolean;
	    problems: string[];
	    dataSince: string[];
	    upstream: string;
	
	    static createFrom(source: any = {}) {
	        return new PlanState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.plan = this.convertValues(source["plan"], Plan);
	        this.exists = source["exists"];
	        this.error = source["error"];
	        this.hash = source["hash"];
	        this.locks = this.convertValues(source["locks"], Lock);
	        this.changed = source["changed"];
	        this.problems = source["problems"];
	        this.dataSince = source["dataSince"];
	        this.upstream = source["upstream"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProjectMeta {
	    id: string;
	    name: string;
	    created: string;
	    version: number;
	
	    static createFrom(source: any = {}) {
	        return new ProjectMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.created = source["created"];
	        this.version = source["version"];
	    }
	}
	export class Project {
	    path: string;
	    meta: ProjectMeta;
	    git: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Project(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.meta = this.convertValues(source["meta"], ProjectMeta);
	        this.git = source["git"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Report {
	    plan: string;
	    planChanged: boolean;
	    correction: string;
	    ledger: AnalysisRecord[];
	    counts: Record<string, number>;
	    hypotheses: HypothesisResult[];
	    deviations: Deviation[];
	    notes: string[];
	    draft: string;
	    draftExists: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.plan = source["plan"];
	        this.planChanged = source["planChanged"];
	        this.correction = source["correction"];
	        this.ledger = this.convertValues(source["ledger"], AnalysisRecord);
	        this.counts = source["counts"];
	        this.hypotheses = this.convertValues(source["hypotheses"], HypothesisResult);
	        this.deviations = this.convertValues(source["deviations"], Deviation);
	        this.notes = source["notes"];
	        this.draft = source["draft"];
	        this.draftExists = source["draftExists"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class Settings {
	    accent: string;
	    glowSize: number;
	    scanlines: boolean;
	    autoUpdate: boolean;
	    lastUpdateCheck: string;
	    providers: llm.Config[];
	    defaultProvider: string;
	    defaultModel: string;
	    checkProvider: string;
	    checkModel: string;
	    writeProvider: string;
	    writeModel: string;
	    recentProjects: string[];
	    libraryPath: string;
	    lastProject: string;
	    clusters: Cluster[];
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.accent = source["accent"];
	        this.glowSize = source["glowSize"];
	        this.scanlines = source["scanlines"];
	        this.autoUpdate = source["autoUpdate"];
	        this.lastUpdateCheck = source["lastUpdateCheck"];
	        this.providers = this.convertValues(source["providers"], llm.Config);
	        this.defaultProvider = source["defaultProvider"];
	        this.defaultModel = source["defaultModel"];
	        this.checkProvider = source["checkProvider"];
	        this.checkModel = source["checkModel"];
	        this.writeProvider = source["writeProvider"];
	        this.writeModel = source["writeModel"];
	        this.recentProjects = source["recentProjects"];
	        this.libraryPath = source["libraryPath"];
	        this.lastProject = source["lastProject"];
	        this.clusters = this.convertValues(source["clusters"], Cluster);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ShareResult {
	    moved: boolean;
	    lines: number;
	    otherBib: string[];
	
	    static createFrom(source: any = {}) {
	        return new ShareResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.moved = source["moved"];
	        this.lines = source["lines"];
	        this.otherBib = source["otherBib"];
	    }
	}
	export class SidecarStatus {
	    state: string;
	    port: number;
	    error: string;
	    log: string[];
	
	    static createFrom(source: any = {}) {
	        return new SidecarStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.port = source["port"];
	        this.error = source["error"];
	        this.log = source["log"];
	    }
	}
	export class SourceStatus {
	    path: string;
	    kind: string;
	    runId: string;
	    runName: string;
	    experiment: string;
	    artifact: string;
	    metric?: string;
	    dataSha?: string;
	    sha256: string;
	    copied: string;
	    state: string;
	    newer: string;
	    newerAt: string;
	    snippet: string;
	    inserted: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SourceStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.runId = source["runId"];
	        this.runName = source["runName"];
	        this.experiment = source["experiment"];
	        this.artifact = source["artifact"];
	        this.metric = source["metric"];
	        this.dataSha = source["dataSha"];
	        this.sha256 = source["sha256"];
	        this.copied = source["copied"];
	        this.state = source["state"];
	        this.newer = source["newer"];
	        this.newerAt = source["newerAt"];
	        this.snippet = source["snippet"];
	        this.inserted = source["inserted"];
	    }
	}
	
	
	export class SyncBox {
	    page: number;
	    x: number;
	    y: number;
	    w: number;
	    h: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncBox(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.page = source["page"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.w = source["w"];
	        this.h = source["h"];
	    }
	}
	export class SyncSpot {
	    file: string;
	    line: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncSpot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.file = source["file"];
	        this.line = source["line"];
	    }
	}
	
	export class TermKinds {
	    shell: string;
	    claude: string;
	
	    static createFrom(source: any = {}) {
	        return new TermKinds(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.shell = source["shell"];
	        this.claude = source["claude"];
	    }
	}
	export class TestOption {
	    key: string;
	    label: string;
	    kind: string;
	    default: string;
	    choices: string[];
	    hint: string;
	
	    static createFrom(source: any = {}) {
	        return new TestOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.kind = source["kind"];
	        this.default = source["default"];
	        this.choices = source["choices"];
	        this.hint = source["hint"];
	    }
	}
	export class TestRole {
	    key: string;
	    label: string;
	    many: boolean;
	    level: string;
	
	    static createFrom(source: any = {}) {
	        return new TestRole(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.many = source["many"];
	        this.level = source["level"];
	    }
	}
	export class TestInfo {
	    id: string;
	    name: string;
	    family: string;
	    effect: string;
	    power: string;
	    bayes: boolean;
	    groups: number;
	    roles: TestRole[];
	    options: TestOption[];
	
	    static createFrom(source: any = {}) {
	        return new TestInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.family = source["family"];
	        this.effect = source["effect"];
	        this.power = source["power"];
	        this.bayes = source["bayes"];
	        this.groups = source["groups"];
	        this.roles = this.convertValues(source["roles"], TestRole);
	        this.options = this.convertValues(source["options"], TestOption);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class TokenInfo {
	    host: string;
	    saved: boolean;
	    kind: string;
	
	    static createFrom(source: any = {}) {
	        return new TokenInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.saved = source["saved"];
	        this.kind = source["kind"];
	    }
	}
	export class TrackingInfo {
	    uri: string;
	    token: string;
	    store: string;
	
	    static createFrom(source: any = {}) {
	        return new TrackingInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.uri = source["uri"];
	        this.token = source["token"];
	        this.store = source["store"];
	    }
	}
	export class UpdateInfo {
	    current: string;
	    latest: string;
	    available: boolean;
	    canInstall: boolean;
	    why: string;
	    notes: string;
	    pageUrl: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.current = source["current"];
	        this.latest = source["latest"];
	        this.available = source["available"];
	        this.canInstall = source["canInstall"];
	        this.why = source["why"];
	        this.notes = source["notes"];
	        this.pageUrl = source["pageUrl"];
	    }
	}
	

}

export namespace tracking {
	
	export class Dataset {
	    name: string;
	    digest: string;
	    source_type: string;
	    source: string;
	    schema?: string;
	    profile?: string;
	
	    static createFrom(source: any = {}) {
	        return new Dataset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.digest = source["digest"];
	        this.source_type = source["source_type"];
	        this.source = source["source"];
	        this.schema = source["schema"];
	        this.profile = source["profile"];
	    }
	}
	export class Tag {
	    key: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new Tag(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.value = source["value"];
	    }
	}
	export class DatasetInput {
	    tags?: Tag[];
	    dataset: Dataset;
	
	    static createFrom(source: any = {}) {
	        return new DatasetInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tags = this.convertValues(source["tags"], Tag);
	        this.dataset = this.convertValues(source["dataset"], Dataset);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Metric {
	    key: string;
	    value: number;
	    timestamp: number;
	    step: number;
	    run_id?: string;
	    model_id?: string;
	    dataset_name?: string;
	    dataset_digest?: string;
	
	    static createFrom(source: any = {}) {
	        return new Metric(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.value = source["value"];
	        this.timestamp = source["timestamp"];
	        this.step = source["step"];
	        this.run_id = source["run_id"];
	        this.model_id = source["model_id"];
	        this.dataset_name = source["dataset_name"];
	        this.dataset_digest = source["dataset_digest"];
	    }
	}
	export class LoggedModelData {
	    params?: Tag[];
	    metrics?: Metric[];
	
	    static createFrom(source: any = {}) {
	        return new LoggedModelData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.params = this.convertValues(source["params"], Tag);
	        this.metrics = this.convertValues(source["metrics"], Metric);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LoggedModelInfo {
	    model_id: string;
	    experiment_id: string;
	    name: string;
	    creation_timestamp_ms: number;
	    last_updated_timestamp_ms: number;
	    artifact_uri: string;
	    status: string;
	    model_type?: string;
	    source_run_id?: string;
	    status_message?: string;
	    tags?: Tag[];
	
	    static createFrom(source: any = {}) {
	        return new LoggedModelInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model_id = source["model_id"];
	        this.experiment_id = source["experiment_id"];
	        this.name = source["name"];
	        this.creation_timestamp_ms = source["creation_timestamp_ms"];
	        this.last_updated_timestamp_ms = source["last_updated_timestamp_ms"];
	        this.artifact_uri = source["artifact_uri"];
	        this.status = source["status"];
	        this.model_type = source["model_type"];
	        this.source_run_id = source["source_run_id"];
	        this.status_message = source["status_message"];
	        this.tags = this.convertValues(source["tags"], Tag);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LoggedModel {
	    info: LoggedModelInfo;
	    data: LoggedModelData;
	
	    static createFrom(source: any = {}) {
	        return new LoggedModel(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.info = this.convertValues(source["info"], LoggedModelInfo);
	        this.data = this.convertValues(source["data"], LoggedModelData);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class ModelOutput {
	    model_id: string;
	    step: number;
	
	    static createFrom(source: any = {}) {
	        return new ModelOutput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model_id = source["model_id"];
	        this.step = source["step"];
	    }
	}
	export class RunOutputs {
	    model_outputs?: ModelOutput[];
	
	    static createFrom(source: any = {}) {
	        return new RunOutputs(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model_outputs = this.convertValues(source["model_outputs"], ModelOutput);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RunInputs {
	    dataset_inputs?: DatasetInput[];
	
	    static createFrom(source: any = {}) {
	        return new RunInputs(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dataset_inputs = this.convertValues(source["dataset_inputs"], DatasetInput);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RunData {
	    metrics?: Metric[];
	    params?: Tag[];
	    tags?: Tag[];
	
	    static createFrom(source: any = {}) {
	        return new RunData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.metrics = this.convertValues(source["metrics"], Metric);
	        this.params = this.convertValues(source["params"], Tag);
	        this.tags = this.convertValues(source["tags"], Tag);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RunInfo {
	    run_id: string;
	    run_uuid: string;
	    run_name: string;
	    experiment_id: string;
	    user_id: string;
	    status: string;
	    start_time: number;
	    end_time?: number;
	    artifact_uri: string;
	    lifecycle_stage: string;
	
	    static createFrom(source: any = {}) {
	        return new RunInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.run_id = source["run_id"];
	        this.run_uuid = source["run_uuid"];
	        this.run_name = source["run_name"];
	        this.experiment_id = source["experiment_id"];
	        this.user_id = source["user_id"];
	        this.status = source["status"];
	        this.start_time = source["start_time"];
	        this.end_time = source["end_time"];
	        this.artifact_uri = source["artifact_uri"];
	        this.lifecycle_stage = source["lifecycle_stage"];
	    }
	}
	export class Run {
	    info: RunInfo;
	    data: RunData;
	    inputs: RunInputs;
	    outputs: RunOutputs;
	
	    static createFrom(source: any = {}) {
	        return new Run(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.info = this.convertValues(source["info"], RunInfo);
	        this.data = this.convertValues(source["data"], RunData);
	        this.inputs = this.convertValues(source["inputs"], RunInputs);
	        this.outputs = this.convertValues(source["outputs"], RunOutputs);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	

}

