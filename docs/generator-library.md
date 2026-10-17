# Общая библиотека генерации

backend/shared/generator — единственный источник канонических артефактов и плана применения. Provisioner импортирует эту библиотеку; executor может сверять сохранённый bundle с графом захваченной ревизии. Перенос не меняет формат bundle, параметры узлов или порядок шагов.

Проверки: go test ./generator ./jobs в backend/shared и go test ./... в backend/provisioner.
