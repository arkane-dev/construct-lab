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
	    recentProjects: string[];
	    libraryPath: string;
	    lastProject: string;
	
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
	        this.recentProjects = source["recentProjects"];
	        this.libraryPath = source["libraryPath"];
	        this.lastProject = source["lastProject"];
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

