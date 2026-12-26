# language: pt
Funcionalidade: Ciclo de vida do processamento de vídeo
  Como usuário autenticado da FIAP X
  Quero enviar vídeos e acompanhar o status
  Para baixar o zip com os frames quando o processamento terminar

  Contexto:
    Dado que estou autenticado como "ana"

  Cenário: Vídeo processado com sucesso
    Quando eu envio o vídeo "ferias.mp4"
    Então o vídeo "ferias.mp4" deve estar com status "PENDING"
    E um evento "video.uploaded" deve ser publicado
    Quando o processador informa que o vídeo "ferias.mp4" começou a ser processado
    Então o vídeo "ferias.mp4" deve estar com status "PROCESSING"
    Quando o processador conclui o vídeo "ferias.mp4" com 12 frames
    Então o vídeo "ferias.mp4" deve estar com status "DONE"
    E eu consigo baixar o arquivo "ferias_frames.zip"

  Cenário: Falha no processamento é compensada
    Quando eu envio o vídeo "corrompido.mp4"
    E o processador informa falha no vídeo "corrompido.mp4" com o motivo "arquivo corrompido"
    Então o vídeo "corrompido.mp4" deve estar com status "FAILED"
    E o motivo da falha deve ser "arquivo corrompido"
    E o download do vídeo "corrompido.mp4" deve ser recusado

  Cenário: Vários vídeos enviados ao mesmo tempo
    Quando eu envio os vídeos "a.mp4, b.mov, c.mkv"
    Então devo ter 3 vídeos na minha listagem
    E 3 eventos "video.uploaded" devem ser publicados

  Cenário: Formato não suportado
    Quando eu envio o vídeo "planilha.xlsx"
    Então o envio deve ser recusado por formato inválido
