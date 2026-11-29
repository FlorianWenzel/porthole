FROM node:22-bookworm-slim
# The fonts the cards are drawn with.
RUN apt-get update \
 && apt-get install -y --no-install-recommends fonts-inter fonts-dejavu-core \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --omit=dev && npm cache clean --force
COPY src ./src
# Fail the build if the fonts are not found: cards without text are useless.
RUN node -e "import('./src/render.js').then(({render})=>{const lit=render('<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 240 240\"><text x=\"60\" y=\"130\" font-size=\"40\" fill=\"white\">Ahoy</text></svg>').pixels.filter(Boolean).length;if(lit<200){console.error('no text drawn');process.exit(1)}})"
USER node
ENV PORT=8080
EXPOSE 8080
CMD ["node", "src/index.js"]
