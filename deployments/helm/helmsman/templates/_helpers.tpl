{{- define "hm.name" -}}
{{- printf "%s-helmsman" .Release.Name | trunc 45 | trimSuffix "-" -}}
{{- end -}}
{{- define "hm.labels" -}}
app.kubernetes.io/name: helmsman
app.kubernetes.io/instance: {{ .Release.Name | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service | quote }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | quote }}
{{- end -}}
{{- define "hm.env" -}}
- name: ENV
  value: production
- name: BROWSER_ORIGIN
  value: {{ default (printf "https://%s" .Values.ingress.host) .Values.http.browserOrigin | quote }}
- name: JWT_SECRET_FILE
  value: /run/helmsman/app/jwt_secret
- name: JWT_ISSUER
  value: {{ .Values.jwt.issuer | quote }}
- name: JWT_AUDIENCE
  value: {{ .Values.jwt.audience | quote }}
- name: JWT_EXPIRY
  value: {{ .Values.jwt.expiry | quote }}
- name: DB_HOST
  value: {{ .Values.database.host | quote }}
- name: DB_PORT
  value: {{ .Values.database.port | quote }}
- name: DB_USER
  value: {{ .Values.database.user | quote }}
- name: DB_NAME
  value: {{ .Values.database.name | quote }}
- name: DB_PASSWORD_FILE
  value: /run/helmsman/app/db_password
- name: DB_SSL_MODE
  value: verify-full
- name: DB_SSL_ROOT_CERT
  value: /run/helmsman/app/{{ .Values.database.caKey }}
- name: AUTH_INTERNAL_URL
  value: http://{{ include "hm.name" . }}-auth:8081
- name: OTEL_EXPORTER_OTLP_ENDPOINT
  value: {{ .Values.tracing.endpoint | quote }}
- name: OTEL_TRACES_SAMPLE_RATIO
  value: {{ .Values.tracing.sampleRatio | quote }}
- name: OTEL_EXPORT_TIMEOUT
  value: {{ .Values.tracing.exportTimeout | quote }}
- name: HTTP_MAX_BODY_BYTES
  value: {{ .Values.http.maxBodyBytes | quote }}
- name: HTTP_RATE_PER_MINUTE
  value: {{ .Values.http.ratePerMinute | quote }}
- name: HTTP_RATE_BURST
  value: {{ .Values.http.rateBurst | quote }}
{{- end -}}
