// Generated from backend/shared/api/openapi.yaml. Do not edit.
export interface paths {
    "/health": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Service liveness */
        get: operations["getHealth"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/register": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Register a viewer account */
        post: operations["register"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/login": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Sign in */
        post: operations["login"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/session": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Get the current browser identity and CSRF token */
        get: operations["getBrowserSession"];
        put?: never;
        /**
         * Sign in with an HttpOnly browser cookie
         * @description Requires the configured Origin and X-Helmsman-CSRF=login. Returns no JWT.
         */
        post: operations["createBrowserSession"];
        /** Revoke the current browser session and clear its cookie */
        delete: operations["deleteBrowserSession"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/projects": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** List projects owned by the caller */
        get: operations["listProjects"];
        put?: never;
        /** Create an owned project */
        post: operations["createProject"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/projects/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        /** Get an owned project */
        get: operations["getProject"];
        /** Update supplied fields of an owned project */
        put: operations["updateProject"];
        post?: never;
        /**
         * Delete an owned project at a confirmed revision
         * @description A missing or invalid expected_revision returns 400. A stale revision, active job or revoked write access returns 409 without deleting the project. Foreign projects return 404.
         */
        delete: operations["deleteProject"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/projects/{id}/revisions": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        /** List project snapshots using current project access */
        get: operations["listProjectRevisions"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/projects/{id}/revisions/{revision}": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
                revision: number;
            };
            cookie?: never;
        };
        /** Read an immutable project snapshot */
        get: operations["getProjectRevision"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/projects/{id}/revisions/{revision}/restore": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
                revision: number;
            };
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * Restore saved content as the current project, preserving current access
         * @description Requires current write access and expected_revision. Existing snapshots and job results stay unchanged.
         */
        post: operations["restoreProjectRevision"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/projects/{id}/bundles": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        /** List the stored packages of an accessible project */
        get: operations["listProjectBundles"];
        put?: never;
        /**
         * Generate and store a package from an immutable project revision
         * @description Uses the saved graph only. Requires current project write access and generation:write in addition to projects:write for API tokens. Does not run commands.
         */
        post: operations["createProjectBundle"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/project-bundles/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        /** Read stored package metadata using current project access */
        get: operations["getProjectBundle"];
        put?: never;
        post?: never;
        /** Delete a package using current project write access */
        delete: operations["deleteProjectBundle"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/project-bundles/{id}/download": {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        /** Download the stored archive without regenerating it */
        get: operations["downloadProjectBundle"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/validate": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Validate topology semantics; failures are returned in errors with HTTP 200 */
        post: operations["validateTopology"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/analyze": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Analyze graph, networks, HA and application dependencies; invalid graphs have no plan */
        post: operations["analyzeTopology"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/generate": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Generate a deterministic host and cluster installation bundle */
        post: operations["generateArtifacts"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/apply": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** Execute a single SSH command; not a graph execution job */
        post: operations["applyCommand"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/catalog": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Read component settings schemas, versions and compatibility */
        get: operations["getCatalog"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/openapi.yaml": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** Read the canonical API specification */
        get: operations["getSpecification"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/jobs": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["listJobs"];
        put?: never;
        post: operations["createJob"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/jobs/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["getJob"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/jobs/{id}/cancel": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["cancelJob"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/jobs/{id}/events": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["streamJobEvents"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/jobs/{id}/result": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["getJobResult"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/jobs/{id}/artifacts": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["listJobArtifacts"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/jobs/{id}/logs": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["downloadJobLogs"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/artifacts/{id}/download": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["downloadArtifact"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/templates": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["listTemplates"];
        put?: never;
        post: operations["createTemplate"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/templates/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["getTemplate"];
        put: operations["updateTemplate"];
        post?: never;
        delete: operations["deleteTemplate"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/teams": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["listTeams"];
        put?: never;
        post: operations["createTeam"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/teams/{id}/members": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["listTeamMembers"];
        put: operations["changeTeamMember"];
        post?: never;
        delete: operations["removeTeamMember"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/providers": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["authProviders"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/oidc/login": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["oidcLogin"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/oidc/callback": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["oidcCallback"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/tokens": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["listAPITokens"];
        put?: never;
        post: operations["createAPIToken"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/auth/tokens/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        delete: operations["revokeAPIToken"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/jobs/{id}/tasks": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["listJobTasks"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/execution/capabilities": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["getExecutionCapabilities"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: {
        /** @enum {string} */
        Role: "viewer" | "editor" | "admin";
        /** @enum {string} */
        NodeType: "control-plane" | "worker" | "etcd" | "load-balancer" | "cni" | "storage" | "ingress" | "registry" | "dns" | "monitoring";
        Point: {
            /** Format: double */
            x: number;
            /** Format: double */
            y: number;
        };
        Viewport: {
            /** Format: double */
            x: number;
            /** Format: double */
            y: number;
            /** Format: double */
            zoom: number;
        };
        Node: {
            id: string;
            type: components["schemas"]["NodeType"];
            name: string;
            ip?: string;
            /** @description Display label in the editor, distinct from the host name. */
            label?: string;
            position?: components["schemas"]["Point"];
            labels?: {
                [key: string]: string;
            };
            properties?: {
                [key: string]: string;
            };
        };
        Edge: {
            id: string;
            source: string;
            target: string;
            source_handle?: string;
            target_handle?: string;
        };
        Topology: {
            nodes: components["schemas"]["Node"][];
            edges: components["schemas"]["Edge"][];
            viewport?: components["schemas"]["Viewport"];
        };
        FieldError: {
            field: string;
            message: string;
        };
        /** @enum {string} */
        ErrorCode: "bad_request" | "validation_failed" | "unauthorized" | "forbidden" | "not_found" | "method_not_allowed" | "conflict" | "payload_too_large" | "rate_limited" | "internal_error" | "upstream_unavailable" | "timeout" | "not_implemented";
        APIError: {
            code: components["schemas"]["ErrorCode"];
            message: string;
            details?: components["schemas"]["FieldError"][];
        };
        ErrorResponse: {
            error: components["schemas"]["APIError"];
            /** Format: uuid */
            request_id: string;
        };
        RegisterRequest: {
            /** @description Email is trimmed and checked by the auth service. */
            email: string;
            /**
             * Format: password
             * @description At least 10 Unicode characters and at most 72 UTF-8 bytes.
             */
            password: string;
        };
        LoginRequest: {
            email: string;
            /** Format: password */
            password: string;
        };
        RegisterResponse: {
            /** Format: uuid */
            id: string;
            /** Format: email */
            email: string;
            role: components["schemas"]["Role"];
        };
        SessionUser: {
            /** Format: uuid */
            id: string;
            /** Format: email */
            email: string;
            role: components["schemas"]["Role"];
            /** Format: date-time */
            expires_at: string;
        };
        BrowserSession: {
            user: components["schemas"]["SessionUser"];
            csrf_token: string;
        };
        LoginResponse: {
            token: string;
        };
        Project: {
            /** Format: uuid */
            team_id?: string;
            access_role?: string;
            /** Format: int64 */
            revision: number;
            /** Format: uuid */
            id: string;
            name: string;
            description: string;
            /** Format: uuid */
            user_id: string;
            topology?: components["schemas"]["StoredTopology"];
            status: string;
            /** Format: date-time */
            created_at: string;
            /** Format: date-time */
            updated_at: string;
        };
        ProjectRevisionSummary: {
            /** Format: uuid */
            project_id: string;
            /** Format: int64 */
            revision: number;
            name: string;
            status: string;
            /** Format: date-time */
            created_at: string;
            /** Format: uuid */
            actor_id?: string;
        };
        ProjectRevision: {
            /** Format: uuid */
            project_id: string;
            /** Format: int64 */
            revision: number;
            name: string;
            description: string;
            status: string;
            topology: components["schemas"]["StoredTopology"];
            /** Format: date-time */
            created_at: string;
            /** Format: uuid */
            actor_id?: string;
        };
        ProjectRevisionPage: {
            items: components["schemas"]["ProjectRevisionSummary"][];
            /** Format: int64 */
            next_before?: number;
        };
        RestoreProjectRevisionRequest: {
            /** Format: int64 */
            expected_revision: number;
        };
        BundleProjectRef: {
            /** Format: uuid */
            id: string;
            /** Format: int64 */
            revision: number;
        };
        CreateProjectBundleRequest: {
            /** Format: int64 */
            revision: number;
        };
        ProjectBundle: {
            /** Format: uuid */
            id: string;
            /** Format: uuid */
            project_id: string;
            /** Format: int64 */
            revision: number;
            project_name: string;
            /** Format: uuid */
            created_by: string;
            /** Format: date-time */
            created_at: string;
            topology_hash: string;
            catalog_revision: string;
            bundle_version: string;
            sha256: string;
            /** Format: int64 */
            size: number;
            file_count: number;
        };
        CreateProjectRequest: {
            /** Format: uuid */
            team_id?: string;
            name: string;
            description?: string;
            topology?: components["schemas"]["StoredTopology"];
        };
        /** @description expected_revision must match the loaded project revision. A stale revision returns 409 without changing the project. Omitted fields stay unchanged; an empty description clears it. topology:null clears the graph. */
        UpdateProjectRequest: {
            /** Format: int64 */
            expected_revision: number;
            name?: string;
            description?: string;
            topology?: components["schemas"]["StoredTopology"];
        };
        ValidateRequest: {
            topology: components["schemas"]["Topology"];
        };
        ValidateResponse: {
            valid: boolean;
            errors: components["schemas"]["FieldError"][];
        };
        AnalysisDependency: {
            node_id: string;
            depends_on: string[];
        };
        AnalysisStage: {
            index: number;
            node_ids: string[];
        };
        /** @description Static checks of the declared core topology, not a live availability test. */
        HAReport: {
            enabled: boolean;
            /** @enum {string} */
            mode: "stacked" | "external";
            resilient: boolean;
            control_planes: number;
            etcd_members: number;
            quorum: number;
            failure_tolerance: number;
            load_balancer_replicas: number;
        };
        AnalyzeResponse: {
            valid: boolean;
            errors: components["schemas"]["FieldError"][];
            warnings: components["schemas"]["FieldError"][];
            node_order: string[];
            stages: components["schemas"]["AnalysisStage"][];
            dependencies: components["schemas"]["AnalysisDependency"][];
            bootstrap_node_id: string;
            api_endpoint: string;
            ha: components["schemas"]["HAReport"];
        };
        GenerateRequest: {
            topology: components["schemas"]["Topology"];
            /** @description Optional version, with or without v; otherwise node properties are used. */
            kubernetes_version?: string;
        };
        Artifact: {
            path: string;
            content: string;
            /** @enum {string} */
            mode: "0600" | "0644" | "0700";
            /** @enum {string} */
            kind: "script" | "config" | "manifest" | "documentation";
            node_id: string;
            sha256: string;
        };
        GenerationStep: {
            id: string;
            node_id: string;
            host: string;
            stage: number;
            title: string;
            artifact_path: string;
            depends_on: string[];
            /** @enum {string} */
            scope: "host" | "cluster" | "operator";
        };
        GenerateResponse: {
            /** @enum {string} */
            bundle_version: "1";
            topology_hash: string;
            catalog_revision: string;
            artifacts: components["schemas"]["Artifact"][];
            steps: components["schemas"]["GenerationStep"][];
            warnings: components["schemas"]["FieldError"][];
            /** @description Compatibility alias of the bootstrap host kubeadm artifact. */
            kubeadm_config: string;
            /** @description Compatibility alias of provision.sh in the bundle. */
            provision_script: string;
            /** @description Compatibility alias of join.sh in the bundle. */
            join_script: string;
        };
        ApplyRequest: {
            host: string;
            /** @default 22 */
            port: number;
            user: string;
            /** Format: password */
            key: string;
            command: string;
        };
        ApplyResponse: {
            /** @enum {string} */
            status: "success";
            stdout: string;
            stderr: string;
        };
        KubernetesVersion: {
            version: string;
            stable: boolean;
        };
        CNI: {
            name: string;
            description: string;
            versions: string[];
        };
        HelmChart: {
            name: string;
            description: string;
            versions: string[];
        };
        SettingSchema: {
            /** @enum {string} */
            type: "string" | "integer";
            title: string;
            default: string | number;
            enum?: string[];
            description?: string;
            /** Format: double */
            minimum?: number;
            /** Format: double */
            maximum?: number;
            minLength?: number;
            maxLength?: number;
            /** @enum {string} */
            format?: "ipv4" | "cidr" | "hostname";
        };
        SettingsSchema: {
            /** @enum {string} */
            type: "object";
            /** @description Unknown legacy configuration keys are preserved. */
            additionalProperties: boolean;
            properties: {
                [key: string]: components["schemas"]["SettingSchema"];
            };
            required: string[];
        };
        ComponentVersion: {
            version: string;
            variant?: string;
            kubernetes_minors: string[];
            /** Format: uri */
            source_url: string;
        };
        CatalogComponent: {
            kind: components["schemas"]["NodeType"];
            label: string;
            short: string;
            description: string;
            /** @enum {string} */
            category: "compute" | "networking" | "storage" | "platform";
            settings_schema: components["schemas"]["SettingsSchema"];
            property_order: string[];
            version_field?: string;
            variant_field?: string;
            versions: components["schemas"]["ComponentVersion"][];
            requires: components["schemas"]["NodeType"][];
        };
        CompatibilityRule: {
            component: components["schemas"]["NodeType"];
            field: string;
            when_field: string;
            when_value: string;
            allowed_values: string[];
            message: string;
        };
        Catalog: {
            revision: string;
            components: components["schemas"]["CatalogComponent"][];
            compatibility_rules: components["schemas"]["CompatibilityRule"][];
            kubernetes_versions: components["schemas"]["KubernetesVersion"][];
            cnis: components["schemas"]["CNI"][];
            helm_charts: components["schemas"]["HelmChart"][];
        };
        Health: {
            /** @enum {string} */
            status: "ok";
            service?: string;
        };
        StoredTopology: {
            nodes: components["schemas"]["Node"][];
            edges: components["schemas"]["Edge"][];
            viewport?: components["schemas"]["Viewport"];
        } | null;
        CreateJobRequest: {
            /** Format: uuid */
            project_id: string;
            /** Format: int64 */
            graph_revision: number;
            mode: string;
            timeout_seconds?: number;
        };
        JobList: components["schemas"]["Job"][];
        Job: {
            /** @enum {string} */
            phase: "plan" | "execute";
            /** Format: date-time */
            deadline_at?: string;
            /** Format: uuid */
            team_id?: string;
            /** Format: uuid */
            id: string;
            /** Format: uuid */
            project_id: string;
            /** Format: uuid */
            user_id: string;
            mode: string;
            status: string;
            /** Format: int64 */
            graph_revision: number;
            topology: components["schemas"]["StoredTopology"];
            topology_hash: string;
            /** Format: date-time */
            created_at: string;
            /** Format: date-time */
            started_at?: string;
            /** Format: date-time */
            completed_at?: string;
            cancel_requested: boolean;
            error: string;
            result_code: string;
        };
        JobEvent: {
            /** Format: int64 */
            sequence: number;
            kind: string;
            message: string;
            step_id: string;
            status: string;
            /** Format: date-time */
            created_at: string;
        };
        JobResult: {
            analysis: components["schemas"]["AnalyzeResponse"];
            bundle: components["schemas"]["GenerateResponse"];
        };
        RunArtifactList: components["schemas"]["RunArtifact"][];
        RunArtifact: {
            /** Format: uuid */
            id: string;
            /** Format: uuid */
            job_id: string;
            path: string;
            kind: string;
            mode: string;
            node_id: string;
            sha256: string;
            /** Format: int64 */
            size: number;
        };
        SavedTemplateList: components["schemas"]["SavedTemplate"][];
        SavedTemplate: {
            /** Format: uuid */
            id: string;
            /** Format: uuid */
            user_id: string;
            name: string;
            description: string;
            /** Format: int64 */
            revision: number;
            /** Format: date-time */
            created_at: string;
            /** Format: date-time */
            updated_at: string;
            topology?: components["schemas"]["StoredTopology"];
        };
        SaveTemplateRequest: {
            name: string;
            description?: string;
            topology: components["schemas"]["StoredTopology"];
            /** Format: int64 */
            expected_revision?: number;
        };
        TeamList: components["schemas"]["Team"][];
        Team: {
            /** Format: uuid */
            id: string;
            /** Format: uuid */
            owner_id: string;
            name: string;
            role: string;
            /** Format: date-time */
            created_at: string;
        };
        CreateTeamRequest: {
            name: string;
        };
        ChangeMemberRequest: {
            /** Format: email */
            email: string;
            role: string;
        };
        TeamMemberList: components["schemas"]["TeamMember"][];
        TeamMember: {
            /** Format: uuid */
            user_id: string;
            email: string;
            role: string;
            /** Format: date-time */
            joined_at: string;
        };
        AuthProviders: {
            oidc: boolean;
        };
        CreateAPITokenRequest: {
            name: string;
            scopes: ("projects:read" | "projects:write" | "jobs:read" | "jobs:write" | "artifacts:read" | "teams:read" | "teams:write" | "templates:read" | "templates:write" | "topology:read" | "generation:write" | "execution:run" | "catalog:read")[];
            /** Format: date-time */
            expires_at: string;
        };
        APITokenMetadata: {
            /** Format: uuid */
            id: string;
            name: string;
            scopes: string[];
            /** Format: date-time */
            expires_at: string;
            /** Format: date-time */
            created_at: string;
            /** Format: date-time */
            last_used_at?: string;
            /** Format: date-time */
            revoked_at?: string;
        };
        CreatedAPIToken: {
            metadata: components["schemas"]["APITokenMetadata"];
            token: string;
        };
        APITokenList: {
            items: components["schemas"]["APITokenMetadata"][];
        };
        JobTask: {
            /** Format: uuid */
            id: string;
            step_id: string;
            node_id: string;
            host: string;
            stage: string;
            scope: string;
            artifact_path: string;
            /** @enum {string} */
            status: "pending" | "running" | "succeeded" | "failed" | "cancelled" | "skipped" | "interrupted";
            message: string;
            /** Format: date-time */
            started_at?: string;
            /** Format: date-time */
            completed_at?: string;
            exit_code?: number;
        };
        JobTaskList: {
            items: components["schemas"]["JobTask"][];
        };
        ExecutionCapabilities: {
            enabled: boolean;
        };
    };
    responses: {
        /** @description Structured error. 400 invalid JSON/schema; 401 invalid credentials/token; 403 insufficient role; 404 missing/foreign resource; 405 wrong method; 409 conflict; 413 body limit; 429 rate/concurrency limit (Retry-After); 500 internal error; 501 unavailable feature; 502 upstream/SSH failure; 504 timeout. */
        Error: {
            headers: {
                "X-Request-ID": components["headers"]["RequestID"];
                /** @description Seconds before retry; present for 429 */
                "Retry-After"?: number;
                /** @description Bearer challenge for authentication middleware failures */
                "WWW-Authenticate"?: string;
                /** @description Supported methods; present for 405 */
                Allow?: string;
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["ErrorResponse"];
            };
        };
    };
    parameters: never;
    requestBodies: never;
    headers: {
        /** @description Request correlation UUID */
        RequestID: string;
    };
    pathItems: never;
}
export type $defs = Record<string, never>;
export interface operations {
    getHealth: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Health"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    register: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["RegisterRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            201: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RegisterResponse"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    login: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["LoginRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["LoginResponse"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    getBrowserSession: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Current browser session; never cached. */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["BrowserSession"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    createBrowserSession: {
        parameters: {
            query?: never;
            header: {
                Origin: string;
                "X-Helmsman-CSRF": "login";
            };
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["LoginRequest"];
            };
        };
        responses: {
            /** @description Browser session created; Set-Cookie is HttpOnly, host-only and SameSite=Lax, Secure on HTTPS. */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["BrowserSession"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    deleteBrowserSession: {
        parameters: {
            query?: never;
            header: {
                Origin: string;
                "X-Helmsman-CSRF": string;
            };
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Session revoked and cookie cleared */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            default: components["responses"]["Error"];
        };
    };
    listProjects: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Project"][];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    createProject: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["CreateProjectRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            201: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Project"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    getProject: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Project"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    updateProject: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["UpdateProjectRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Project"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    deleteProject: {
        parameters: {
            query: {
                expected_revision: number;
            };
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Deleted; empty response body */
            204: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content?: never;
            };
            default: components["responses"]["Error"];
        };
    };
    listProjectRevisions: {
        parameters: {
            query?: {
                before?: number;
                limit?: number;
            };
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Descending revisions; summaries exclude graph bodies. */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ProjectRevisionPage"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    getProjectRevision: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
                revision: number;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Historical metadata and graph; current project permissions apply. */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ProjectRevision"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    restoreProjectRevision: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
                revision: number;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["RestoreProjectRevisionRequest"];
            };
        };
        responses: {
            /** @description Updated current project; restoring identical content is a no-op. */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Project"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    listProjectBundles: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description At most 50 archives, newest first. */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ProjectBundle"][];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    createProjectBundle: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["CreateProjectBundleRequest"];
            };
        };
        responses: {
            /** @description The exact archive bytes are committed. */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ProjectBundle"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    getProjectBundle: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Immutable package metadata. */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ProjectBundle"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    deleteProjectBundle: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Package deleted; project and revision history stay unchanged. */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            default: components["responses"]["Error"];
        };
    };
    downloadProjectBundle: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Exact stored TAR bytes, with X-Artifact-SHA256 and Content-Length. */
            200: {
                headers: {
                    "X-Artifact-SHA256"?: string;
                    "X-Project-ID"?: string;
                    "X-Project-Revision"?: number;
                    "Content-Length"?: number;
                    [name: string]: unknown;
                };
                content: {
                    "application/x-tar": string;
                };
            };
            default: components["responses"]["Error"];
        };
    };
    validateTopology: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ValidateRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ValidateResponse"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    analyzeTopology: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ValidateRequest"];
            };
        };
        responses: {
            /** @description Analysis result; semantic errors are returned with valid false */
            200: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AnalyzeResponse"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    generateArtifacts: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["GenerateRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["GenerateResponse"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    applyCommand: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ApplyRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ApplyResponse"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    getCatalog: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    "X-Request-ID": components["headers"]["RequestID"];
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Catalog"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    getSpecification: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description OpenAPI 3.0.3 YAML */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/yaml": string;
                };
            };
            default: components["responses"]["Error"];
        };
    };
    listJobs: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["JobList"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    createJob: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["CreateJobRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            202: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Job"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    getJob: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Job"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    cancelJob: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Job"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    streamJobEvents: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "text/event-stream": string;
                };
            };
            default: components["responses"]["Error"];
        };
    };
    getJobResult: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["JobResult"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    listJobArtifacts: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["RunArtifactList"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    downloadJobLogs: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/x-ndjson": string;
                };
            };
            default: components["responses"]["Error"];
        };
    };
    downloadArtifact: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/octet-stream": string;
                };
            };
            default: components["responses"]["Error"];
        };
    };
    listTemplates: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["SavedTemplateList"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    createTemplate: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["SaveTemplateRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["SavedTemplate"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    getTemplate: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["SavedTemplate"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    updateTemplate: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["SaveTemplateRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["SavedTemplate"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    deleteTemplate: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            default: components["responses"]["Error"];
        };
    };
    listTeams: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TeamList"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    createTeam: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["CreateTeamRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Team"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    listTeamMembers: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["TeamMemberList"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    changeTeamMember: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ChangeMemberRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            default: components["responses"]["Error"];
        };
    };
    removeTeamMember: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ChangeMemberRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            default: components["responses"]["Error"];
        };
    };
    authProviders: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AuthProviders"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    oidcLogin: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            302: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            default: components["responses"]["Error"];
        };
    };
    oidcCallback: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            302: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            default: components["responses"]["Error"];
        };
    };
    listAPITokens: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["APITokenList"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    createAPIToken: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["CreateAPITokenRequest"];
            };
        };
        responses: {
            /** @description Successful response */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["CreatedAPIToken"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    revokeAPIToken: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            default: components["responses"]["Error"];
        };
    };
    listJobTasks: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Successful response */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["JobTaskList"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
    getExecutionCapabilities: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Execution configuration for this credential */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ExecutionCapabilities"];
                };
            };
            default: components["responses"]["Error"];
        };
    };
}
