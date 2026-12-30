{{- define "peerphonic.frontend" -}}
{{- $settings := index .root.Values .component -}}
{{- with .root }}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ $.name }}
  labels:
    {{- include "peerphonic.labels" . | nindent 4 }}
spec:
  replicas: {{ $settings.replicaCount }}
  selector:
    matchLabels:
      {{- include "peerphonic.frontendSelectorLabels" $ | nindent 6 }}
  template:
    metadata:
      labels:
        {{- include "peerphonic.frontendSelectorLabels" $ | nindent 8 }}
      annotations:
        checksum/config: {{ include (print .Template.BasePath "/" $.component "-configmap.yaml") . | sha256sum }}
    spec:
      automountServiceAccountToken: false
      {{- with $settings.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      securityContext:
        {{- toYaml $settings.podSecurityContext | nindent 8 }}
      containers:
        - name: {{ $.component }}
          image: "{{ $settings.image.repository }}:{{ default .Chart.AppVersion $settings.image.tag }}"
          imagePullPolicy: {{ $settings.image.pullPolicy }}
          securityContext:
            {{- toYaml $settings.securityContext | nindent 12 }}
          ports:
            - name: http
              containerPort: 8080
              protocol: TCP
          readinessProbe:
            httpGet:
              path: /
              port: http
            initialDelaySeconds: 2
            periodSeconds: 5
          livenessProbe:
            httpGet:
              path: /
              port: http
            initialDelaySeconds: 10
            periodSeconds: 15
          resources:
            {{- toYaml $settings.resources | nindent 12 }}
          volumeMounts:
            - name: nginx-config
              mountPath: /etc/nginx/conf.d/default.conf
              subPath: default.conf
              readOnly: true
      volumes:
        - name: nginx-config
          configMap:
            name: {{ $.name }}
      {{- with .Values.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.affinity }}
      affinity:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.tolerations }}
      tolerations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
---
apiVersion: v1
kind: Service
metadata:
  name: {{ $.name }}
  labels:
    {{- include "peerphonic.labels" . | nindent 4 }}
spec:
  type: {{ $settings.service.type }}
  selector:
    {{- include "peerphonic.frontendSelectorLabels" $ | nindent 4 }}
  ports:
    - name: http
      port: {{ $settings.service.port }}
      targetPort: http
      protocol: TCP
{{- end }}
{{- end }}

{{- define "peerphonic.frontendIngress" -}}
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: {{ .name }}
  labels:
    {{- include "peerphonic.labels" .root | nindent 4 }}
  {{- with .ingress.annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  {{- with .ingress.className }}
  ingressClassName: {{ . }}
  {{- end }}
  {{- with .ingress.tls }}
  tls:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  rules:
    {{- range .ingress.hosts }}
    - host: {{ .host | quote }}
      http:
        paths:
          {{- range .paths }}
          - path: {{ .path }}
            pathType: {{ .pathType }}
            backend:
              service:
                name: {{ $.serviceName }}
                port:
                  number: {{ $.port }}
          {{- end }}
    {{- end }}
{{- end }}
